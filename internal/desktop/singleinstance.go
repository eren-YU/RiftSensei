package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	probeTimeout    = 180 * time.Millisecond
	maxProbeBodyLen = 64 << 10
	maxProbeWorkers = 16
)

type statusProbePayload struct {
	AppSignature string  `json:"appSignature"`
	Mode         string  `json:"mode"`
	SgpServerId  *string `json:"sgpServerId"`
}

func isRiftSenseiStatus(p statusProbePayload) bool {
	if strings.EqualFold(strings.TrimSpace(p.AppSignature), "riftsensei") {
		return true
	}
	mode := strings.TrimSpace(p.Mode)
	return (mode == "sandbox" || mode == "live") && p.SgpServerId != nil
}

func newProbeClient() *http.Client {
	transport := &http.Transport{
		DisableKeepAlives: true,
		Proxy:             nil,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   probeTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func probePort(ctx context.Context, client *http.Client, port int) (string, bool) {
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	reqCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url+"/api/status", nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", false
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return "", false
	}

	var payload statusProbePayload
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxProbeBodyLen))
	if err := dec.Decode(&payload); err != nil {
		return "", false
	}
	if !isRiftSenseiStatus(payload) {
		return "", false
	}
	return url, true
}

// TryWakeExistingInstance probes http://127.0.0.1:<port>/api/status across
// startPort..maxPort (180ms timeout per probe). It only matches responses that
// strictly identify RiftSensei via appSignature == "riftsensei" or valid
// mode ("sandbox"|"live") together with an explicit sgpServerId field.
// When an existing instance is found, openBrowserFn(url) is invoked and true is returned.
func TryWakeExistingInstance(startPort, maxPort int, openBrowserFn func(string)) bool {
	if startPort <= 0 {
		startPort = 18765
	}
	if startPort > 65535 {
		return false
	}
	if maxPort < startPort {
		maxPort = startPort
	}
	if maxPort > 65535 {
		maxPort = 65535
	}

	client := newProbeClient()
	defer client.CloseIdleConnections()

	// Fast path: check startPort first with zero goroutine overhead.
	if url, ok := probePort(context.Background(), client, startPort); ok {
		if openBrowserFn != nil {
			openBrowserFn(url)
		}
		return true
	}
	if startPort == maxPort {
		return false
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	total := maxPort - startPort
	workers := total
	if workers > maxProbeWorkers {
		workers = maxProbeWorkers
	}

	ports := make(chan int, total)
	for p := startPort + 1; p <= maxPort; p++ {
		ports <- p
	}
	close(ports)

	var (
		mu       sync.Mutex
		foundURL string
		found    bool
		wg       sync.WaitGroup
	)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for port := range ports {
				if ctx.Err() != nil {
					return
				}
				if url, ok := probePort(ctx, client, port); ok {
					mu.Lock()
					if !found {
						found = true
						foundURL = url
						cancel()
					}
					mu.Unlock()
					return
				}
			}
		}()
	}

	wg.Wait()
	if !found {
		return false
	}
	if openBrowserFn != nil {
		openBrowserFn(foundURL)
	}
	return true
}
