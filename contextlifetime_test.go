package geos

import (
	"runtime"
	"runtime/cgo"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/alecthomas/assert/v2"
)

func TestContextLifetime(t *testing.T) {
	for _, tc := range []struct {
		name string
		use  func(*testing.T, *Context)
	}{
		{
			name: "bare",
		},
		{
			name: "cached_readers_and_writers",
			use: func(t *testing.T, c *Context) {
				t.Helper()
				g, err := c.NewGeomFromWKT("POINT (1 2)")
				assert.NoError(t, err)
				_, err = c.NewGeomFromWKB(g.ToWKB())
				assert.NoError(t, err)
				_, err = c.NewGeomFromWKB(g.ToEWKBWithSRID())
				assert.NoError(t, err)
				_, err = c.NewGeomFromGeoJSON(g.ToGeoJSON(0))
				assert.NoError(t, err)
				assert.Equal(t, "POINT (1 2)", g.ToWKT())
			},
		},
		{
			name: "error_callback",
			use: func(t *testing.T, c *Context) {
				t.Helper()
				g, err := c.NewGeomFromWKT("invalid")
				assert.Error(t, err)
				assert.Zero(t, g)
				g, err = c.NewGeomFromWKT("POINT (1 2)")
				assert.NoError(t, err)
				assert.NotZero(t, g)
			},
		},
		{
			name: "prepared_geometry",
			use: func(t *testing.T, c *Context) {
				t.Helper()
				g, err := c.NewGeomFromWKT("POLYGON ((0 0, 2 0, 2 2, 0 2, 0 0))")
				assert.NoError(t, err)
				assert.True(t, g.Prepare().ContainsXY(1, 1))
			},
		},
		{
			name: "collection_ownership",
			use: func(t *testing.T, c *Context) {
				t.Helper()
				point := c.NewPointFromXY(1, 2)
				collection := c.NewCollection(TypeIDGeometryCollection, []*Geom{point, point})
				assert.Equal(t, 2, collection.NumGeometries())
			},
		},
		{
			name: "released_collection",
			use: func(t *testing.T, c *Context) {
				t.Helper()
				point := c.NewPointFromXY(1, 2)
				collection := c.NewCollection(TypeIDGeometryCollection, []*Geom{point, point})
				members := collection.ReleaseCollection()
				assert.Equal(t, 2, len(members))
				assert.Equal(t, 0, collection.NumGeometries())
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refs, cleaned, handle := observeContextLifetime(t, tc.use)
			waitForContextCleanup(t, refs, cleaned, handle)
		})
	}
}

func observeContextLifetime(t *testing.T, use func(*testing.T, *Context)) (*atomic.Int64, <-chan struct{}, cgo.Handle) {
	t.Helper()
	c := NewContext()
	cleaned := make(chan struct{})
	runtime.AddCleanup(c, func(done chan struct{}) { close(done) }, cleaned)
	if use != nil {
		use(t, c)
	}
	return &c.refCount, cleaned, c.errPHandle
}

func TestContextLifetimeWaitsForContextLock(t *testing.T) {
	state, contextRef, cleaned := lockContextForCleanup()

	func() {
		defer state.mutex.Unlock()
		deadline := time.Now().Add(10 * time.Second)
		for contextRef.Value() != nil && time.Now().Before(deadline) {
			runtime.GC()
		}
		assert.Zero(t, contextRef.Value(), "context remained reachable")
		for range 5 {
			runtime.GC()
			runtime.Gosched()
		}
		assert.Equal(t, int64(1), state.refCount.Load(), "native context was released while locked")
		assert.False(t, contextHandleDeleted(state.errPHandle))
	}()

	waitForContextCleanup(t, &state.refCount, cleaned, state.errPHandle)
}

func lockContextForCleanup() (*contextState, weak.Pointer[Context], <-chan struct{}) {
	c := NewContext()
	cleaned := make(chan struct{})
	runtime.AddCleanup(c, func(done chan struct{}) { close(done) }, cleaned)
	c.mutex.Lock()
	return c.contextState, weak.Make(c), cleaned
}

func waitForContextCleanup(t *testing.T, refs *atomic.Int64, cleaned <-chan struct{}, handle cgo.Handle) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		select {
		case <-cleaned:
			if refs.Load() == 0 && contextHandleDeleted(handle) {
				return
			}
		default:
		}
		runtime.Gosched()
	}
	t.Fatalf("context cleanup did not release all native resources: remaining references = %d", refs.Load())
}

func contextHandleDeleted(handle cgo.Handle) (deleted bool) {
	defer func() { deleted = recover() != nil }()
	handle.Value()
	return false
}
