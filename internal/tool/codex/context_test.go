package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestCanceledCodexRequestsStopTheirWorkers(t *testing.T) {
	for _, kind := range []string{"account", "register", "unregister"} {
		t.Run(kind, func(t *testing.T) {
			testutil.Sandbox(t)
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(t.TempDir(), "worker.pid")
			home := tool.Home{Dir: t.TempDir(), Bin: self, Env: append(os.Environ(), "AIMS_TEST_CODEX_CONTEXT_WORKER="+marker)}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				switch kind {
				case "account":
					account := New().Account(ctx, home)
					if account.LoggedIn != nil {
						done <- errors.New("canceled account check invented login status")
						return
					}
					done <- ctx.Err()
				case "register":
					done <- New().RegisterMCP(ctx, home, tool.MCPServer{Name: "fixture"})
				case "unregister":
					_, err := New().UnregisterMCP(ctx, home, "fixture")
					done <- err
				}
			}()
			var pid int
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
				if data, err := os.ReadFile(marker); err == nil {
					pid, _ = strconv.Atoi(string(data))
					if pid > 0 {
						break
					}
				}
				time.Sleep(10 * time.Millisecond)
			}
			if pid == 0 {
				t.Fatal("dummy Codex worker never started")
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation was lost: %v", err)
				}
			case <-time.After(8 * time.Second):
				if worker, err := os.FindProcess(pid); err == nil {
					_ = worker.Kill()
					_ = worker.Release()
				}
				select {
				case <-done:
				case <-time.After(3 * time.Second):
				}
				t.Fatal("worker continued after request cancellation")
			}
			if proc.Alive(pid) {
				t.Fatal("Codex worker survived the completed canceled request")
			}
		})
	}
}

func TestAppServerProtocolFailureAndCancellation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX helper")
	}
	for _, tc := range []struct{ name, script, want string }{
		{"rejected", `read -r line
echo '{"id":0,"error":{"message":"rejected fixture"}}'`, "rejected fixture"},
		{"inherited stdout", `sleep 6 & wait`, "did not answer in time"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "codex")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+tc.script+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			timeout := 8 * time.Second
			if tc.name == "inherited stdout" {
				timeout = 750 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			start := time.Now()
			_, err := rpc(ctx, tool.Home{Bin: bin}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) || (tc.name == "inherited stdout" && time.Since(start) > 4*time.Second) {
				t.Fatalf("unexpected result after %s: %v", time.Since(start), err)
			}
		})
	}
}

func TestMissingAccountOrLimitsIsUnknown(t *testing.T) {
	for _, data := range []string{"null", "{}"} {
		if p := interpret(&reply{Result: []byte(data)}, nil); p.Status != tool.ProbeError {
			t.Errorf("accepted missing account: %+v", p)
		}
		if p := interpret(&reply{Result: []byte(`{"account":{"type":"chatgpt"}}`)}, &reply{Result: []byte(data)}); p.UsageReported || p.UsageError == "" {
			t.Errorf("accepted missing quota: %+v", p)
		}
	}
	if p := interpret(&reply{Result: []byte(`{"account":null,"requiresOpenaiAuth":false}`)}, nil); p.Status != tool.ProbeOK {
		t.Fatalf("broke explicit no-auth backend: %+v", p)
	}
}
