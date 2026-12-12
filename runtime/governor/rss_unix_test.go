//go:build unix

package governor_test

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krewire/krewire/runtime/governor"
	"github.com/krewire/krewire/runtime/pool"
)

const helperEnv = "KREWIRE_GOVERNOR_TEST_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) == "server" {
		governedServer()
		return
	}
	os.Exit(m.Run())
}

// governedServer serves requests through a bounded pool with the governor
// at the recommended 16 MiB soft / 24 MiB hard limits.
func governedServer() {
	g := governor.New(governor.Config{SoftLimit: 16 << 20, HardLimit: 24 << 20})
	go g.Run(context.Background())
	p := pool.New(pool.Config{Workers: 256, Queue: 1024, Policy: pool.Reject})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(2)
	}
	fmt.Println(ln.Addr())
	http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 32<<10) // 32 KiB working set per request
		t, err := p.Submit(r.Context(), func(context.Context) error {
			sum := sha256.Sum256(body)
			copy(body, sum[:])
			return nil
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		t.Wait(r.Context())
		w.Write(body[:32])
	}))
}

// TestGovernedRSSUnderLoad samples the RSS of the governed server under
// continuous load from 32 keep-alive clients (#172/#174: 10-30 MB).
func TestGovernedRSSUnderLoad(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("measurement (not meaningful under -short or -race)")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"=server")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	addr, _ := bufio.NewReader(out).ReadString('\n')
	addr = strings.TrimSpace(addr)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 32}}
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				resp, err := client.Get("http://" + addr + "/")
				if err != nil {
					continue
				}
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				mu.Lock()
				codes[resp.StatusCode]++
				mu.Unlock()
			}
		}()
	}
	time.Sleep(time.Second)
	var lo, hi, sum float64
	const n = 20
	for i := range n {
		o, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(cmd.Process.Pid)).Output()
		if err != nil {
			t.Fatal(err)
		}
		kb, _ := strconv.ParseFloat(strings.TrimSpace(string(o)), 64)
		mb := kb / 1024
		if i == 0 || mb < lo {
			lo = mb
		}
		hi, sum = max(hi, mb), sum+mb
		time.Sleep(200 * time.Millisecond)
	}
	close(stop)
	wg.Wait()
	t.Logf("governed RSS MiB under load: min=%.1f avg=%.1f max=%.1f (n=%d) responses=%v", lo, sum/n, hi, n, codes)
	if hi > 30 {
		t.Errorf("RSS %.1f MiB exceeds the 30 MB envelope", hi)
	}
}
