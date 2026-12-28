package gemini

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewClient(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		apiKey  string
		wantErr bool
		errMsg  string
	}{
		{
			name:    "empty API key returns error",
			apiKey:  "",
			wantErr: true,
			errMsg:  "API key is required",
		},
		{
			name:    "whitespace-only API key is treated as valid input",
			apiKey:  "   ",
			wantErr: false, // The SDK will validate, we just check non-empty.
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			client, err := NewClient(ctx, tt.apiKey)

			if tt.wantErr {
				require.Error(t, err)
				require.Nil(t, client)
				require.Contains(t, err.Error(), tt.errMsg)
			} else {
				// With a non-empty key, NewClient should succeed.
				// The actual API validation happens on first request.
				require.NoError(t, err)
				require.NotNil(t, client)
			}
		})
	}
}

func TestReceiptUsesGeminiProxy(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "generativelanguage.googleapis.com:443" {
			t.Errorf("unexpected proxy request: %s %s", r.Method, r.Host)
		}
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	t.Cleanup(proxy.Close)
	t.Setenv("GEMINI_PROXY_URL", proxy.URL)

	client, err := NewClient(t.Context(), "fake-key")
	require.NoError(t, err)
	_, err = client.ParseReceipt(t.Context(), []byte("receipt"), "image/jpeg")
	require.ErrorContains(t, err, "Proxy Authentication Required")
}

func TestNewClientInvalidProxy(t *testing.T) {
	for _, raw := range []string{"proxy:8888", "http://:8888", "ftp://proxy", "http://bad%zz"} {
		t.Setenv("GEMINI_PROXY_URL", raw)
		_, err := NewClient(t.Context(), "fake-key")
		require.ErrorContains(t, err, "invalid GEMINI_PROXY_URL")
	}
}

func TestModelsAdapter_GenerateContent_NilModels(t *testing.T) {
	t.Parallel()

	adapter := &modelsAdapter{}
	resp, err := adapter.GenerateContent(context.Background(), ModelName, nil, nil)
	require.Error(t, err)
	require.Nil(t, resp)
	require.Contains(t, err.Error(), "genai models client is nil")
}
