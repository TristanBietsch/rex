package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/registry"
	"github.com/tristanbietsch/rex/internal/daemon/state"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// startCloudServer is startAckServer with Config.Cloud set as asked.
func startCloudServer(t *testing.T, cloud bool) *ackEnv {
	t.Helper()
	dir, err := os.MkdirTemp("", "rex-cloud")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	reg, err := registry.Load("")
	require.NoError(t, err)
	e := &ackEnv{sock: filepath.Join(dir, "rex.sock"), dir: dir}
	e.srv, err = New(Config{Socket: e.sock, StateDir: dir, Registry: reg, Store: state.NewStore(), Cloud: cloud})
	require.NoError(t, err)
	serveTest(t, e.srv)
	return e
}

// A daemon that runs in the cloud marks every session it spawns, on the
// board and in meta.json. A local daemon marks none.
func TestSpawn_MarksCloudSessions(t *testing.T) {
	for _, cloud := range []bool{true, false} {
		e := startCloudServer(t, cloud)
		conn := dialTest(t, e.sock)
		w, r, _ := helloAs(t, conn, "rex-cli")
		require.NoError(t, w.WriteIntent(protocol.IntentNewSession, "n-1",
			protocol.NewSession{ToolID: "echo", ModelID: "short", Slug: "probe", CWD: e.dir}))
		id := ackSessionID(t, conn, r, "n-1")

		live, ok := e.srv.cfg.Store.Get(id)
		require.True(t, ok)
		require.Equal(t, cloud, live.Cloud, "live session, cloud=%v", cloud)
		require.Equal(t, cloud, live.Summary().Cloud, "summary, cloud=%v", cloud)

		require.Eventually(t, func() bool {
			sess, err := state.LoadMeta(e.dir, id)
			return err == nil && sess.Cloud == cloud
		}, 5e9, 1e7, "meta.json cloud=%v", cloud)
	}
}
