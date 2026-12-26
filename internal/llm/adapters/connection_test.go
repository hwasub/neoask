package adapters_test

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/llm/adapters"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextRequestReusesTheConnection(t *testing.T) {
	var connections atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		body, _ := json.Marshal(map[string]any{"output_text": validClassifierAssessmentJSON()})
		_, _ = w.Write(body)
		w.(http.Flusher).Flush()
		// The end of a chunked response arrives after its last byte of JSON.
		time.Sleep(20 * time.Millisecond)
		fmt.Fprintln(w)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.Start()
	defer server.Close()

	cfg := config.DefaultModel(config.ProviderOpenAI)
	cfg.APIKey = sptr("test-key")
	adapter, err := adapters.NewOpenAIAdapter(cfg, adapters.OpenAIOptions{BaseURL: server.URL, Client: server.Client()})
	require.NoError(t, err)
	for range 3 {
		_, err := adapter.ReviewCommand(t.Context(), classifierInput())
		require.NoError(t, err)
	}
	assert.EqualValues(t, 1, connections.Load())
}
