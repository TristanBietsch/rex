package boot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/registry"
	"github.com/tristanbietsch/rex/internal/daemon/server"
	"github.com/tristanbietsch/rex/internal/daemon/state"
)

func recv(t *testing.T, out <-chan sent) sent {
	t.Helper()
	select {
	case got := <-out:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("no lua send")
		return sent{}
	}
}

// R20: rex reload rebuilds init.lua's runtime; a file that fails keeps the
// previous handlers and the error names file:line.
func TestLuaHostReload(t *testing.T) {
	store := state.NewStore()
	out := make(chan sent, 8)
	path := writeInitLua(t, `rex.on("session_added", function(s) rex.send(s.id, "v1") end)`)
	rt, stop, _ := startLua(path, store, testOptions(store, out))
	h := &LuaHost{path: path, store: store, opts: testOptions(store, out), rt: rt, stop: stop}
	t.Cleanup(h.Close)

	require.NoError(t, store.Add(newSession("a")))
	require.Equal(t, sent{"a", "v1"}, recv(t, out))

	require.NoError(t, os.WriteFile(path, []byte(`rex.on("session_added", function(s) rex.send(s.id, "v2") end)`), 0o600))
	require.NoError(t, h.Reload())
	require.NoError(t, store.Add(newSession("b")))
	require.Equal(t, sent{"b", "v2"}, recv(t, out), "new handlers, and only them")
	select {
	case extra := <-out:
		t.Fatalf("old handler still ran: %v", extra)
	case <-time.After(100 * time.Millisecond):
	}

	require.NoError(t, os.WriteFile(path, []byte("rex.on(\n  oops oops\n"), 0o600))
	err := h.Reload()
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "init.lua:"), err.Error())
	require.NoError(t, store.Add(newSession("c")))
	require.Equal(t, sent{"c", "v2"}, recv(t, out), "a failed reload keeps the previous handlers")
}

func TestLuaFileError_FileLine(t *testing.T) {
	err := luaFileError(errors.New(`lua: LoadFile "/x/init.lua": /x/init.lua line:2(column:11) near 'oops':   syntax error `))
	require.Equal(t, "/x/init.lua:2: near 'oops':   syntax error", err.Error())
	err = luaFileError(errors.New("lua: LoadFile \"/x/init.lua\": /x/init.lua:4: boom\nstack traceback:\n\t[G]: ?"))
	require.Equal(t, "/x/init.lua:4: boom", err.Error())
}

// R20 review: a reload that races the daemon's shutdown installs nothing
// after Close.
func TestLuaHostReloadAfterClose(t *testing.T) {
	store := state.NewStore()
	out := make(chan sent, 8)
	path := writeInitLua(t, `rex.on("session_added", function(s) rex.send(s.id, "v1") end)`)
	h := &LuaHost{path: path, store: store, opts: testOptions(store, out)}
	h.Close()
	require.NoError(t, h.Reload())
	require.Nil(t, h.rt)
	require.NoError(t, store.Add(newSession("a")))
	select {
	case got := <-out:
		t.Fatalf("a closed host ran a handler: %v", got)
	case <-time.After(100 * time.Millisecond):
	}
}

// A broken init.lua at startup becomes a startup warning (it reaches the
// board in the Snapshot); fixing the file and reloading clears it.
func TestLuaHostStartupWarning(t *testing.T) {
	store := state.NewStore()
	srv, err := server.New(server.Config{Socket: filepath.Join(t.TempDir(), "s.sock"), Registry: &registry.Registry{}, Store: store})
	require.NoError(t, err)
	path := writeInitLua(t, "rex.on(\n  oops oops\n")
	hub, _ := newHub(t, "lua_config_path: "+path+"\n", time.Now().Add(-time.Hour))

	h := StartLuaHost(srv, store, hub.Current())
	t.Cleanup(h.Close)
	got := srv.StartupWarnings()
	require.Len(t, got, 1)
	require.Contains(t, got[0], "init.lua failed to load")
	require.Contains(t, got[0], "init.lua:", "names file:line")

	require.NoError(t, os.WriteFile(path, []byte(`rex.on("session_added", function() end)`), 0o600))
	require.NoError(t, h.Reload())
	require.Empty(t, srv.StartupWarnings(), "a good reload clears it")

	require.NoError(t, os.WriteFile(path, []byte("rex.on(\n  oops oops\n"), 0o600))
	require.Error(t, h.Reload())
	require.Len(t, srv.StartupWarnings(), 1, "a later bad reload warns again")
}
