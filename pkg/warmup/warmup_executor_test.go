package warmup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ctrl "sigs.k8s.io/controller-runtime"
)

func TestWarmupExecutor_Execute_HTTP(t *testing.T) {
	logger := ctrl.Log.WithName("test")

	tests := []struct {
		name           string
		config         *Config
		serverHandler  http.HandlerFunc
		wantSuccess    bool
		wantErrContain string
	}{
		{
			name: "successful warmup",
			config: &Config{
				Endpoint:     "/warmup",
				RequestCount: 3,
				Timeout:      5 * time.Second,
				Protocol:     ProtocolHTTP,
				GRPCPayload:  DefaultGRPCPayload,
				PodName:      "test-pod",
				PodNamespace: "default",
			},
			serverHandler: func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Warmup-Request") != "true" {
					t.Error("expected X-Warmup-Request header")
				}
				if r.Header.Get("User-Agent") != "kube-booster/1.0" {
					t.Error("expected User-Agent header")
				}
				w.WriteHeader(http.StatusOK)
			},
			wantSuccess: true,
		},
		{
			name: "warmup with server errors",
			config: &Config{
				Endpoint:     "/warmup",
				RequestCount: 3,
				Timeout:      5 * time.Second,
				Protocol:     ProtocolHTTP,
				GRPCPayload:  DefaultGRPCPayload,
				PodName:      "test-pod",
				PodNamespace: "default",
			},
			serverHandler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
			wantSuccess: false,
		},
		{
			name: "no pod IP",
			config: &Config{
				Endpoint:     "/warmup",
				RequestCount: 3,
				Timeout:      5 * time.Second,
				Protocol:     ProtocolHTTP,
				GRPCPayload:  DefaultGRPCPayload,
				PodIP:        "",
				PodName:      "test-pod",
				PodNamespace: "default",
			},
			wantSuccess:    false,
			wantErrContain: "pod IP not set",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var server *httptest.Server
			if tt.serverHandler != nil {
				server = httptest.NewServer(tt.serverHandler)
				defer server.Close()

				addr := server.Listener.Addr().String()
				parts := strings.Split(addr, ":")
				if len(parts) == 2 {
					tt.config.PodIP = parts[0]
					tt.config.Port = parsePort(parts[1])
				}
			}

			executor := NewWarmupExecutor(logger)
			result := executor.Execute(context.Background(), tt.config)

			if tt.wantErrContain != "" {
				if result.Error == nil {
					t.Errorf("Execute() expected error containing %q, got nil", tt.wantErrContain)
					return
				}
				if !strings.Contains(result.Error.Error(), tt.wantErrContain) &&
					!strings.Contains(result.Message, tt.wantErrContain) {
					t.Errorf("Execute() error = %v, message = %v, want containing %q",
						result.Error, result.Message, tt.wantErrContain)
				}
				return
			}

			if tt.wantSuccess && !result.Success {
				t.Errorf("Execute() Success = %v, want true. Message: %s", result.Success, result.Message)
			}
			if !tt.wantSuccess && result.Success && result.Error == nil {
				t.Errorf("Execute() Success = %v, want false", result.Success)
			}
		})
	}
}

func TestWarmupExecutor_Execute_ContextCancellation(t *testing.T) {
	logger := ctrl.Log.WithName("test")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	addr := server.Listener.Addr().String()
	parts := strings.Split(addr, ":")
	config := &Config{
		Endpoint:     "/",
		RequestCount: 10,
		Timeout:      30 * time.Second,
		Protocol:     ProtocolHTTP,
		GRPCPayload:  DefaultGRPCPayload,
		PodIP:        parts[0],
		Port:         parsePort(parts[1]),
		PodName:      "test-pod",
		PodNamespace: "default",
	}

	executor := NewWarmupExecutor(logger)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	result := executor.Execute(ctx, config)

	if result.Error == nil {
		t.Error("Execute() expected context error, got nil")
	}
	if result.Error != context.DeadlineExceeded {
		t.Errorf("Execute() error = %v, want context.DeadlineExceeded", result.Error)
	}
}

func TestWarmupExecutor_Execute_MetricsCollection(t *testing.T) {
	logger := ctrl.Log.WithName("test")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	addr := server.Listener.Addr().String()
	parts := strings.Split(addr, ":")
	config := &Config{
		Endpoint:     "/",
		RequestCount: 5,
		Timeout:      10 * time.Second,
		Protocol:     ProtocolHTTP,
		GRPCPayload:  DefaultGRPCPayload,
		PodIP:        parts[0],
		Port:         parsePort(parts[1]),
		PodName:      "test-pod",
		PodNamespace: "default",
	}

	executor := NewWarmupExecutor(logger)
	result := executor.Execute(context.Background(), config)

	if !result.Success {
		t.Errorf("Execute() Success = false, want true. Message: %s", result.Message)
	}
	if result.RequestsCompleted < 1 {
		t.Errorf("Execute() RequestsCompleted = %d, want > 0", result.RequestsCompleted)
	}
	if result.TotalDuration == 0 {
		t.Error("Execute() TotalDuration = 0, want > 0")
	}
	if result.LatencyP50 == 0 {
		t.Error("Execute() LatencyP50 = 0, want > 0")
	}
	if result.Message == "" {
		t.Error("Execute() Message is empty")
	}
}

func TestWarmupExecutor_Execute_GRPC(t *testing.T) {
	logger := ctrl.Log.WithName("test")

	// Happy path: gRPC server with reflection enabled.
	addr, stop := startTestGRPCServer(t, true)
	defer stop()

	parts := strings.Split(addr, ":")
	config := &Config{
		RequestCount: 3,
		Timeout:      10 * time.Second,
		Protocol:     ProtocolGRPC,
		GRPCMethod:   "grpc.health.v1.Health/Check",
		GRPCPayload:  DefaultGRPCPayload,
		PodIP:        parts[0],
		Port:         parsePort(parts[1]),
		PodName:      "test-pod",
		PodNamespace: "default",
	}

	executor := NewWarmupExecutor(logger)
	result := executor.Execute(context.Background(), config)

	if !result.Success {
		t.Errorf("Execute() gRPC Success = false, want true. Message: %s, Error: %v",
			result.Message, result.Error)
	}
}

func TestWarmupExecutor_Execute_GRPC_NoReflection(t *testing.T) {
	logger := ctrl.Log.WithName("test")

	// Fail-open path: gRPC server without reflection — warmup fails but pod still marked ready.
	addr, stop := startTestGRPCServer(t, false)
	defer stop()

	parts := strings.Split(addr, ":")
	config := &Config{
		RequestCount: 3,
		Timeout:      5 * time.Second,
		Protocol:     ProtocolGRPC,
		GRPCMethod:   "grpc.health.v1.Health/Check",
		GRPCPayload:  DefaultGRPCPayload,
		PodIP:        parts[0],
		Port:         parsePort(parts[1]),
		PodName:      "test-pod",
		PodNamespace: "default",
	}

	executor := NewWarmupExecutor(logger)
	result := executor.Execute(context.Background(), config)

	if result.Success {
		t.Errorf("Execute() gRPC (no reflection) Success = true, want false")
	}
	// No panic: executor applied fail-open (no crash, result returned).
}

func TestCalculatePercentiles(t *testing.T) {
	tests := []struct {
		name      string
		latencies []time.Duration
		wantP50   time.Duration
		wantP99   time.Duration
	}{
		{
			name:      "empty slice",
			latencies: nil,
			wantP50:   0,
			wantP99:   0,
		},
		{
			name:      "single element",
			latencies: []time.Duration{100 * time.Millisecond},
			wantP50:   100 * time.Millisecond,
			wantP99:   100 * time.Millisecond,
		},
		{
			name: "known values",
			latencies: []time.Duration{
				10 * time.Millisecond,
				20 * time.Millisecond,
				30 * time.Millisecond,
				40 * time.Millisecond,
				50 * time.Millisecond,
				60 * time.Millisecond,
				70 * time.Millisecond,
				80 * time.Millisecond,
				90 * time.Millisecond,
				100 * time.Millisecond,
			},
			wantP50: 50 * time.Millisecond,  // nearest-rank: index 4 (ceil(500/100)-1=4) → 50ms
			wantP99: 100 * time.Millisecond, // nearest-rank: index 9 (ceil(990/100)-1=9)
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p50, p99 := calculatePercentiles(tt.latencies)
			if p50 != tt.wantP50 {
				t.Errorf("calculatePercentiles() p50 = %v, want %v", p50, tt.wantP50)
			}
			if p99 != tt.wantP99 {
				t.Errorf("calculatePercentiles() p99 = %v, want %v", p99, tt.wantP99)
			}
		})
	}
}

func parsePort(s string) int {
	port := 0
	for _, c := range s {
		if c >= '0' && c <= '9' {
			port = port*10 + int(c-'0')
		}
	}
	return port
}

func TestWarmupExecutor_Execute_GRPC_NoReflection_StopsOnPermanentError(t *testing.T) {
	logger := ctrl.Log.WithName("test")

	// A server without reflection cannot serve any request: the reflection
	// failure is permanent, so the loop must stop after the first attempt.
	addr, stop := startTestGRPCServer(t, false)
	defer stop()

	parts := strings.Split(addr, ":")
	config := &Config{
		RequestCount: 10,
		Timeout:      30 * time.Second,
		Protocol:     ProtocolGRPC,
		GRPCMethod:   "grpc.health.v1.Health/Check",
		GRPCPayload:  DefaultGRPCPayload,
		PodIP:        parts[0],
		Port:         parsePort(parts[1]),
		PodName:      "test-pod",
		PodNamespace: "default",
	}

	executor := NewWarmupExecutor(logger)
	result := executor.Execute(context.Background(), config)

	if result.Success {
		t.Errorf("Execute() Success = true, want false")
	}
	if result.RequestsCompleted != 0 {
		t.Errorf("Execute() RequestsCompleted = %d, want 0", result.RequestsCompleted)
	}
	if result.RequestsFailed != 1 {
		t.Errorf("Execute() RequestsFailed = %d, want 1 (loop must stop on the first permanent error)", result.RequestsFailed)
	}
}
