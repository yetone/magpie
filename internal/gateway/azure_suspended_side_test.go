package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #10844 (sibling of e46a265c61): embeddings, speech, transcriptions and
// videos reach an Azure key the same way chats and drawings do. Each path
// notes an answered key (servedSideKey), rests a 401 after an answer as
// suspended with background probing (restSuspendedSide), routes around it
// while down, and sends requests back once Azure's deployments list answers.
func TestAzureEmbeddingsSpeechTranscriptionsVideosRestSuspended(t *testing.T) {
	type pathCase struct {
		name      string
		model     string
		suffix    string
		group     string
		videoKind bool
		okCT      string
		okBody    string
		call      func(t *testing.T, s *Server, groupID string)
	}
	cases := []pathCase{
		{
			name:   "embeddings",
			model:  "text-embedding-3-small",
			suffix: "/embeddings",
			group:  "embed-g",
			okCT:   "application/json",
			okBody: `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}],"usage":{"prompt_tokens":2,"total_tokens":2}}`,
			call: func(t *testing.T, s *Server, groupID string) {
				t.Helper()
				if code, raw := postJSON(t, s, "/v1/embeddings", `{"model":"group/`+groupID+`","input":"hi"}`); code != 200 {
					t.Fatalf("embeddings: %d %s", code, raw)
				}
			},
		},
		{
			name:   "speech",
			model:  "tts-1",
			suffix: "/audio/speech",
			group:  "speech-g",
			okCT:   "audio/mpeg",
			okBody: "ID3fake-mp3-bytes",
			call: func(t *testing.T, s *Server, groupID string) {
				t.Helper()
				if code, raw := postJSON(t, s, "/v1/audio/speech", `{"model":"group/`+groupID+`","input":"hi","voice":"alloy"}`); code != 200 {
					t.Fatalf("speech: %d %s", code, raw)
				}
			},
		},
		{
			name:   "transcriptions",
			model:  "whisper-1",
			suffix: "/audio/transcriptions",
			group:  "asr-g",
			okCT:   "application/json",
			okBody: `{"text":"hello"}`,
			call: func(t *testing.T, s *Server, groupID string) {
				t.Helper()
				var buf bytes.Buffer
				mw := multipart.NewWriter(&buf)
				if err := mw.WriteField("model", "group/"+groupID); err != nil {
					t.Fatal(err)
				}
				fw, err := mw.CreateFormFile("file", "clip.wav")
				if err != nil {
					t.Fatal(err)
				}
				fw.Write([]byte("RIFF0000WAVEfmt "))
				mw.Close()
				req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", &buf)
				req.Header.Set("Content-Type", mw.FormDataContentType())
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, req)
				if rec.Code != 200 {
					t.Fatalf("transcriptions: %d %s", rec.Code, rec.Body.String())
				}
			},
		},
		{
			name:      "videos",
			model:     "sora-2",
			suffix:    "/videos",
			group:     "video-g",
			videoKind: true,
			okCT:      "application/json",
			okBody:    `{"id":"vid_123","object":"video","status":"queued"}`,
			call: func(t *testing.T, s *Server, groupID string) {
				t.Helper()
				if code, raw := postJSON(t, s, "/v1/videos", `{"model":"group/`+groupID+`","prompt":"a magpie flying"}`); code != 200 {
					t.Fatalf("videos: %d %s", code, raw)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			var down atomic.Bool
			var lists, azHits, bkHits atomic.Int32
			az := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				isCall := strings.HasSuffix(r.URL.Path, tc.suffix)
				if isCall {
					azHits.Add(1)
				} else {
					lists.Add(1)
				}
				switch {
				case down.Load():
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					io.WriteString(w, azureDenied)
				case isCall:
					w.Header().Set("Content-Type", tc.okCT)
					io.WriteString(w, tc.okBody)
				default:
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, `{"data":[{"id":"`+tc.model+`","object":"model"}]}`)
				}
			}))
			t.Cleanup(az.Close)
			bk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				if !strings.HasSuffix(r.URL.Path, tc.suffix) {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				bkHits.Add(1)
				w.Header().Set("Content-Type", tc.okCT)
				io.WriteString(w, tc.okBody)
			}))
			t.Cleanup(bk.Close)

			azP := provider.Provider{ID: "az", Name: "Azure", Preset: provider.AzurePreset, Key: "az-key", Chat: az.URL + "/openai/v1", Models: []string{tc.model}}
			bkP := provider.Provider{ID: "bk", Name: "Backup", Key: "bk-key", Chat: bk.URL + "/v1", Models: []string{tc.model}}
			for _, p := range []provider.Provider{azP, bkP} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			if tc.videoKind {
				for _, ref := range []string{"az/" + tc.model, "bk/" + tc.model} {
					if err := provider.SetModelKind(ref, provider.KindVideo); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := provider.SaveGroup(provider.Group{Name: tc.group, Members: []string{"az/" + tc.model, "bk/" + tc.model}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}

			s := New()
			steps, was := restProbeSteps, listForProbe
			restProbeSteps = []time.Duration{20 * time.Millisecond, 40 * time.Millisecond}
			listForProbe = func(ctx context.Context, p provider.Provider) error { _, err := p.List(ctx); return err }
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { s.keepProbingRests(ctx); close(done) }()
			t.Cleanup(func() { cancel(); <-done; restProbeSteps, listForProbe = steps, was })
			untilState(t, "the probe loop to start", func() bool {
				restProbes.Lock()
				defer restProbes.Unlock()
				return restProbes.asking[s]
			})

			// 1. Working Azure key answers and records last-served.
			tc.call(t, s, tc.group)
			if azHits.Load() != 1 || bkHits.Load() != 0 {
				t.Fatalf("working Azure key: az %d, bk %d, want 1 and 0", azHits.Load(), bkHits.Load())
			}

			// 2. Azure disables subscription (401): fails over to backup, rests Azure suspended with probing.
			down.Store(true)
			tc.call(t, s, tc.group)
			rs := restsUnder("az")
			if len(rs) != 1 {
				t.Fatalf("rests %+v, want 1 suspended rest", rs)
			}
			if r := rs[0]; r.Why != failSuspended || r.By != "suspended" || !r.Probed || r.Status != http.StatusUnauthorized {
				t.Fatalf("suspended rest = %+v, want why=%s by=suspended probed=true status=401", r, failSuspended)
			}

			// 3. While down, probe polls deployments and requests skip Azure completely.
			untilState(t, "probe to poll while suspended", func() bool { return lists.Load() >= 2 })
			tc.call(t, s, tc.group)
			if azHits.Load() != 2 || bkHits.Load() != 2 || len(restsUnder("az")) != 1 {
				t.Fatalf("while suspended: az %d, bk %d, rests %+v, want az=2 bk=2 rests=1", azHits.Load(), bkHits.Load(), restsUnder("az"))
			}

			// 4. Azure re-enables subscription: probe lifts rest, next request returns to Azure.
			down.Store(false)
			untilState(t, "probe to lift suspended rest", func() bool { return len(restsUnder("az")) == 0 })
			tc.call(t, s, tc.group)
			if azHits.Load() != 3 || bkHits.Load() != 2 {
				t.Fatalf("after recovery: az %d, bk %d, want 3 and 2", azHits.Load(), bkHits.Load())
			}
		})
	}
}

// #10844: suspended rests are persisted in rests.json across restarts, and
// a restarted gateway keeps skipping the suspended key while automatically
// resuming its background probe until Azure answers again.
func TestAzureSuspendedRestPersistsAcrossRestart(t *testing.T) {
	fresh(t)
	var down atomic.Bool
	var lists, azHits, bkHits atomic.Int32
	embedBody := `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1]}],"usage":{"prompt_tokens":1,"total_tokens":1}}`
	az := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		isEmbed := strings.HasSuffix(r.URL.Path, "/embeddings")
		if isEmbed {
			azHits.Add(1)
		} else {
			lists.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case down.Load():
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, azureDenied)
		case isEmbed:
			io.WriteString(w, embedBody)
		default:
			io.WriteString(w, `{"data":[{"id":"text-embedding-3-small","object":"model"}]}`)
		}
	}))
	t.Cleanup(az.Close)
	bk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if !strings.HasSuffix(r.URL.Path, "/embeddings") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		bkHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, embedBody)
	}))
	t.Cleanup(bk.Close)

	for _, p := range []provider.Provider{
		{ID: "az", Name: "Azure", Preset: provider.AzurePreset, Key: "az-key", Chat: az.URL + "/openai/v1", Models: []string{"text-embedding-3-small"}},
		{ID: "bk", Name: "Backup", Key: "bk-key", Chat: bk.URL + "/v1", Models: []string{"text-embedding-3-small"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "emb", Members: []string{"az/text-embedding-3-small", "bk/text-embedding-3-small"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}

	steps, was := restProbeSteps, listForProbe
	restProbeSteps = []time.Duration{20 * time.Millisecond, 40 * time.Millisecond}
	listForProbe = func(ctx context.Context, p provider.Provider) error { _, err := p.List(ctx); return err }
	t.Cleanup(func() { restProbeSteps, listForProbe = steps, was })

	embed := func(s *Server) {
		t.Helper()
		if code, raw := postJSON(t, s, "/v1/embeddings", `{"model":"group/emb","input":"hi"}`); code != 200 {
			t.Fatalf("embeddings: %d %s", code, raw)
		}
	}

	// Process 1: Azure answers, then suspends -> rest saved to rests.json.
	s1 := New()
	ctx1, cancel1 := context.WithCancel(context.Background())
	done1 := make(chan struct{})
	go func() { s1.keepProbingRests(ctx1); close(done1) }()
	untilState(t, "s1 probe loop", func() bool {
		restProbes.Lock()
		defer restProbes.Unlock()
		return restProbes.asking[s1]
	})

	embed(s1)
	down.Store(true)
	embed(s1)
	if len(restsUnder("az")) != 1 {
		t.Fatalf("s1 rests = %+v, want 1 suspended rest", restsUnder("az"))
	}
	cancel1()
	<-done1

	// Confirm rests.json persisted the suspended rest on disk.
	rawRests, err := os.ReadFile(restsPath())
	if err != nil {
		t.Fatalf("rests.json not written: %v", err)
	}
	if !strings.Contains(string(rawRests), `"suspended"`) {
		t.Fatalf("rests.json missing suspended rest: %s", rawRests)
	}

	// Simulate process restart: wipe all in-memory rest & probe state while keeping rests.json.
	restingUntil.Lock()
	restingUntil.m = map[string]time.Time{}
	restingUntil.note = map[string]Rest{}
	restingUntil.askedResting = map[string]time.Time{}
	restingUntil.Unlock()
	restsLoaded.Lock()
	restsLoaded.from = map[string]bool{}
	restsLoaded.Unlock()
	restProbes.Lock()
	restProbes.m = map[string]restProbe{}
	restProbes.lifted = map[string]time.Time{}
	restProbes.missed = map[string]bool{}
	restProbes.Unlock()
	listsBefore := lists.Load()

	// Process 2 starts up: loads rests.json and automatically re-queues the probe.
	s2 := New()
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan struct{})
	go func() { s2.keepProbingRests(ctx2); close(done2) }()
	t.Cleanup(func() { cancel2(); <-done2 })

	untilState(t, "s2 to restore suspended rest and probe", func() bool {
		return len(restsUnder("az")) == 1 && lists.Load() > listsBefore
	})

	// Request after restart skips Azure completely and goes straight to backup.
	embed(s2)
	if azHits.Load() != 2 || bkHits.Load() != 2 {
		t.Fatalf("after restart while still down: az %d, bk %d, want 2 and 2", azHits.Load(), bkHits.Load())
	}

	// Azure enables the subscription again: s2's resumed probe lifts it and clears rests.json.
	down.Store(false)
	untilState(t, "s2 probe to lift restored suspended rest", func() bool {
		return len(restsUnder("az")) == 0
	})
	embed(s2)
	if azHits.Load() != 3 || bkHits.Load() != 2 {
		t.Fatalf("after s2 probe recovery: az %d, bk %d, want 3 and 2", azHits.Load(), bkHits.Load())
	}
	// the probe lifts the rest first, and writes the file after
	untilState(t, "rests.json to drop the lifted rest", func() bool {
		b, err := os.ReadFile(restsPath())
		return errors.Is(err, fs.ErrNotExist) || err == nil && !strings.Contains(string(b), `"suspended"`)
	})
}
