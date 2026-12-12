## Improvements
- Improved how the gateway scans large request bodies, stopping at the byte that appears least often to speed up processing.

## Performance

### Performance: less CPU searching each large request

Before routing a request, the gateway looks for about twenty markers in its body (tool types, image formats, call ids). Each search used to stop at the byte a fixed table called rarest. In a real Claude Code request that byte was often common (`v`, `\`), so the search stopped thousands of times for nothing. A body of 64 KB or more is now sampled once, and each search stops at the byte that body really holds least.

| Measure | Before | After | Change |
| --- | --- | --- | --- |
| The 11 searches of one 424 KB Claude Code request (Mac, Apple M5 Pro) | 1.27 ms | 0.78 ms | **−39%** |
| CPU spent searching, 300 such requests (Mac, Apple M5 Pro) | 0.60 s | 0.36 s | **−40%** |
| Process CPU per request, whole gateway path (Mac, Apple M5 Pro, 8 runs) | 14.29 ms | 13.54 ms | **−5.2%** |
| 2 MB Responses request (Mac, Apple M5 Pro) | 41.8 ms | 37.1 ms | **−11%** |

### Install

Download from [usemagpie.ai](https://usemagpie.ai), or `curl -fsSL https://usemagpie.ai/install.sh | sh`. An installed magpie updates itself.

- **macOS (Apple Silicon):** `magpie-darwin-arm64.dmg`
- **macOS (Intel):** `magpie-darwin-amd64.dmg`
- **Windows:** `magpie-windows-amd64.exe` (ARM: `magpie-windows-arm64.exe`)
- **Linux:** `magpie-linux-amd64` / `magpie-linux-arm64` (needs GTK 3 and WebKitGTK 4.1)
- **Terminal only:** `magpie-cli-<os>-<arch>`

<!-- lang:zh -->

## 改进
- 改进了网关扫描大型请求体的方式，在最不常出现的字节处停止，以加快处理速度。

## 性能

### 性能：处理大请求时搜索用的 CPU 更少

转发请求前，网关要在请求体里找二十来个标记（工具类型、图片格式、调用 id）。以前每次搜索都按一张固定的表选“最少见”的字节来停靠，可在真实的 Claude Code 请求里这个字节往往很常见（`v`、`\`），白白停几千次。现在 64 KB 以上的请求体先抽样一次，每次搜索都停在这个请求体里真正最少见的字节上。

| 指标 | 优化前 | 优化后 | 变化 |
| --- | --- | --- | --- |
| 一个 424 KB Claude Code 请求的 11 次搜索（Mac，Apple M5 Pro） | 1.27 ms | 0.78 ms | **−39%** |
| 300 个这样的请求花在搜索上的 CPU（Mac，Apple M5 Pro） | 0.60 s | 0.36 s | **−40%** |
| 整条网关路径每个请求的进程 CPU（Mac，Apple M5 Pro，8 轮） | 14.29 ms | 13.54 ms | **−5.2%** |
| 2 MB 的 Responses 请求（Mac，Apple M5 Pro） | 41.8 ms | 37.1 ms | **−11%** |

### 安装

从 [usemagpie.ai](https://usemagpie.ai) 下载，或运行 `curl -fsSL https://usemagpie.ai/install.sh | sh`。已安装的 magpie 会自动更新。

