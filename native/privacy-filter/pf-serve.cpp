// pf-serve runs OpenAI's Privacy Filter for magpie's masking (internal/pii):
// a process of its own, so the model's 1.6 GB is let go by ending it and a
// crash in a GPU driver ends no gateway.
//
//   pf-serve <model.gguf> [threshold]
//   pf-serve --devices
//
// It loads the model on a GPU when there is one, runs a few texts so the
// GPU's kernels are built before the first request, and writes one JSON
// line: {"device":…,"id":…,"gpu":…,"ms":…}, or {"error":…} and exits 1.
// PF_DEVICE picks where: "cpu", a GPU by its ggml name (--devices' "id",
// "Vulkan1"), or, unset or "auto", the discrete GPU with the most memory,
// else an integrated one. --devices writes the GPUs there are as one JSON
// line, {"devices":[{"id":…,"description":…,"type":"gpu"|"igpu",
// "memory":bytes}]}, and exits. Then, until stdin ends, each request is
//
//   u32 n, then n times: u32 len, len bytes of UTF-8
//
// and each reply is u32 0 and, for each text in order, u32 count and count
// times: i32 start, i32 end (byte offsets), f32 score, u8 len, the label;
// or u32 1, u32 len and an error's text. Little-endian throughout.
#include "pf.h"
#include "ggml-backend.h"

#include <chrono>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <string>
#include <vector>

#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif

static bool read_all(void * p, size_t n) {
    return n == 0 || std::fread(p, 1, n, stdin) == n;
}

static uint32_t le32(const unsigned char * b) {
    return (uint32_t) b[0] | (uint32_t) b[1] << 8 | (uint32_t) b[2] << 16 | (uint32_t) b[3] << 24;
}

static void put32(std::string & out, uint32_t v) {
    const char b[4] = {(char) (v & 0xff), (char) (v >> 8 & 0xff), (char) (v >> 16 & 0xff), (char) (v >> 24 & 0xff)};
    out.append(b, 4);
}

static std::string json_str(const std::string & s) {
    std::string o = "\"";
    for (unsigned char c : s) {
        if (c == '"' || c == '\\') {
            o += '\\';
            o += (char) c;
        } else if (c < 0x20) {
            char b[8];
            std::snprintf(b, sizeof b, "\\u%04x", c);
            o += b;
        } else {
            o += (char) c;
        }
    }
    return o + "\"";
}

static void hello(const std::string & line) {
    std::fwrite(line.data(), 1, line.size(), stdout);
    std::fputc('\n', stdout);
    std::fflush(stdout);
}

// gpus are the GPUs, discrete and integrated, in ggml's order: what pf's
// "gpu:N" counts. The backends compiled in register as the registry is
// first asked, so this needs no pf_load before it.
static std::vector<ggml_backend_dev_t> gpus() {
    std::vector<ggml_backend_dev_t> out;
    for (size_t i = 0; i < ggml_backend_dev_count(); i++) {
        ggml_backend_dev_t d = ggml_backend_dev_get(i);
        const enum ggml_backend_dev_type t = ggml_backend_dev_type(d);
        if (t == GGML_BACKEND_DEVICE_TYPE_GPU || t == GGML_BACKEND_DEVICE_TYPE_IGPU) {
            out.push_back(d);
        }
    }
    return out;
}

static size_t memory_of(ggml_backend_dev_t d) {
    size_t free = 0, total = 0;
    ggml_backend_dev_memory(d, &free, &total);
    return total;
}

// order is the GPUs to try, by their index in gpus: the one want names
// alone (none when it isn't there, and missing says so); or, for "" and
// "auto", every one, the discrete GPU with the most memory first, then the
// other discrete ones and the integrated ones, in ggml's order. pf's own
// "gpu" took the first discrete GPU ggml listed, which on a computer with
// a small card for the display beside a big one was often the small one
// (gunmu0721 on X).
static std::vector<int> order(const std::vector<ggml_backend_dev_t> & g, const std::string & want, bool & missing) {
    std::vector<int> out;
    missing = false;
    if (!want.empty() && want != "auto") {
        for (size_t i = 0; i < g.size(); i++) {
            if (want == ggml_backend_dev_name(g[i])) {
                out.push_back((int) i);
                return out;
            }
        }
        missing = true;
    }
    int best = -1;
    size_t most = 0;
    for (size_t i = 0; i < g.size(); i++) {
        if (ggml_backend_dev_type(g[i]) == GGML_BACKEND_DEVICE_TYPE_GPU && (best < 0 || memory_of(g[i]) > most)) {
            best = (int) i;
            most = memory_of(g[i]);
        }
    }
    if (best >= 0) {
        out.push_back(best);
    }
    for (int want_type : {(int) GGML_BACKEND_DEVICE_TYPE_GPU, (int) GGML_BACKEND_DEVICE_TYPE_IGPU}) {
        for (size_t i = 0; i < g.size(); i++) {
            if ((int) i != best && (int) ggml_backend_dev_type(g[i]) == want_type) {
                out.push_back((int) i);
            }
        }
    }
    return out;
}

static std::string gpu_name(ggml_backend_dev_t d) {
    return std::string(ggml_backend_reg_name(ggml_backend_dev_backend_reg(d))) + ": " + ggml_backend_dev_description(d);
}

static int list_devices() {
    std::string out = "{\"devices\":[";
    const std::vector<ggml_backend_dev_t> g = gpus();
    for (size_t i = 0; i < g.size(); i++) {
        if (i > 0) {
            out += ",";
        }
        out += "{\"id\":" + json_str(ggml_backend_dev_name(g[i])) + ",\"description\":" + json_str(ggml_backend_dev_description(g[i])) +
               ",\"type\":" + (ggml_backend_dev_type(g[i]) == GGML_BACKEND_DEVICE_TYPE_GPU ? "\"gpu\"" : "\"igpu\"") +
               ",\"memory\":" + std::to_string(memory_of(g[i])) + "}";
    }
    hello(out + "]}");
    return 0;
}

int main(int argc, char ** argv) {
#ifdef _WIN32
    _setmode(_fileno(stdin), _O_BINARY);
    _setmode(_fileno(stdout), _O_BINARY);
#endif
    if (argc < 2) {
        hello("{\"error\":\"usage: pf-serve <model.gguf> [threshold] | pf-serve --devices\"}");
        return 2;
    }
    if (std::strcmp(argv[1], "--devices") == 0) {
        return list_devices();
    }
    const float threshold = argc > 2 ? (float) std::atof(argv[2]) : 0.5f;
    const auto t0 = std::chrono::steady_clock::now();

    const char * env = std::getenv("PF_DEVICE");
    const std::string want = env ? env : "";
    pf_ctx * ctx = nullptr;
    std::string device, id, gpu_error;
    if (want != "cpu") {
        const std::vector<ggml_backend_dev_t> g = gpus();
        bool missing = false;
        const std::vector<int> try_on = order(g, want, missing);
        // a GPU picked in Settings that is gone (taken out, its driver
        // removed): the others are tried, as for none picked
        const std::string gone = missing ? want + " isn't there" : "";
        for (int i : try_on) {
            ctx = pf_load(argv[1], ("gpu:" + std::to_string(i)).c_str(), 0);
            if (ctx && !pf_last_error(ctx)) {
                device = gpu_name(g[i]);
                id = ggml_backend_dev_name(g[i]);
                break;
            }
            gpu_error = ctx && pf_last_error(ctx) ? pf_last_error(ctx) : "the GPU didn't load the model";
            pf_free(ctx);
            ctx = nullptr;
        }
        if (ctx || try_on.empty()) {
            gpu_error = ctx || !gone.empty() ? gone : "no GPU";
        } else if (!gone.empty()) {
            gpu_error = gone + "; " + gpu_error;
        }
    }
    if (!ctx) {
        ctx = pf_load(argv[1], "cpu", 0);
        if (!ctx || pf_last_error(ctx)) {
            hello("{\"error\":" + json_str(ctx && pf_last_error(ctx) ? pf_last_error(ctx) : "the model didn't load") + "}");
            return 1;
        }
        device = "cpu";
    }

    // the GPU's kernels are built on first use, a second or more: here,
    // not on a request
    // in a short text and longer ones, as kernels are picked by size
    std::string warm = "Hi Bob";
    for (int n : {0, 1, 12, 48}) {
        while ((int) warm.size() < n * 160) {
            warm += " Ask Jane Doe at jane.doe@example.com or +1 415 555 0100 about 221B Baker Street, account 12345678.";
        }
        pf_entity * ents = nullptr;
        size_t ne = 0;
        if (pf_classify(ctx, warm.data(), warm.size(), threshold, &ents, &ne) != 0) {
            hello("{\"error\":" + json_str(std::string("warm-up: ") + (pf_last_error(ctx) ? pf_last_error(ctx) : "failed")) + "}");
            return 1;
        }
        pf_entities_free(ents, ne);
    }
    const long long ms = (long long) std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now() - t0).count();
    std::string h = "{\"device\":" + json_str(device) + ",\"id\":" + json_str(id) + ",\"gpu\":" + (device == "cpu" ? "false" : "true") + ",\"ms\":" + std::to_string(ms);
    if (!gpu_error.empty()) {
        h += ",\"gpuError\":" + json_str(gpu_error);
    }
    hello(h + "}");

    std::vector<std::string> texts;
    std::string out;
    for (;;) {
        unsigned char b[4];
        if (!read_all(b, 4)) {
            break;
        }
        const uint32_t n = le32(b);
        texts.assign(n, std::string());
        bool ok = true;
        for (uint32_t i = 0; i < n && ok; i++) {
            ok = read_all(b, 4);
            if (ok) {
                texts[i].resize(le32(b));
                ok = read_all(texts[i].data(), texts[i].size());
            }
        }
        if (!ok) {
            break;
        }
        out.clear();
        put32(out, 0);
        for (const std::string & t : texts) {
            pf_entity * ents = nullptr;
            size_t ne = 0;
            if (!t.empty() && pf_classify(ctx, t.data(), t.size(), threshold, &ents, &ne) != 0) {
                const std::string e = pf_last_error(ctx) ? pf_last_error(ctx) : "classify failed";
                out.clear();
                put32(out, 1);
                put32(out, (uint32_t) e.size());
                out += e;
                break;
            }
            put32(out, (uint32_t) ne);
            for (size_t i = 0; i < ne; i++) {
                put32(out, (uint32_t) ents[i].start);
                put32(out, (uint32_t) ents[i].end);
                uint32_t f;
                std::memcpy(&f, &ents[i].score, 4);
                put32(out, f);
                const size_t ll = std::strlen(ents[i].label);
                out += (char) (ll > 255 ? 255 : ll);
                out.append(ents[i].label, ll > 255 ? 255 : ll);
            }
            pf_entities_free(ents, ne);
        }
        if (std::fwrite(out.data(), 1, out.size(), stdout) != out.size() || std::fflush(stdout) != 0) {
            break;
        }
    }
    pf_free(ctx);
    return 0;
}
