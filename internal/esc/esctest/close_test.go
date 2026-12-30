package esctest

import (
	"net"
	"net/http"
	"net/http/httptrace"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A closing server must leave the connections of [http.DefaultTransport] alone,
// because parallel tests share them.
//
//nolint:paralleltest // Checks reuse of the process-wide default transport.
func TestCloseKeepsSharedConnections(t *testing.T) {
	srv := New("tok", nil)
	t.Cleanup(srv.Close)
	reused := func() bool {
		t.Helper()
		var info httptrace.GotConnInfo
		ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
			GotConn: func(got httptrace.GotConnInfo) { info = got },
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, srv.URL, nil)
		require.NoError(t, err)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())
		return info.Reused
	}
	reused()
	require.True(t, reused(), "the second request must reuse the connection")
	closed := New("tok", nil)
	closed.Close()
	_, err := net.DialTimeout("tcp", closed.http.Listener.Addr().String(), time.Second)
	require.Error(t, err, "Close must stop the server")
	assert.True(t, reused(), "closing another server must not drop the connection")
}
