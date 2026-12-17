package geos_test

import (
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/alecthomas/assert/v2"

	"github.com/twpayne/go-geos"
)

func TestContextLifetimeWithLiveResource(t *testing.T) {
	for _, tc := range []struct {
		name     string
		newCheck func(*testing.T, *geos.Context) func(*testing.T)
	}{
		{
			name: "geometry",
			newCheck: func(t *testing.T, c *geos.Context) func(*testing.T) {
				t.Helper()
				g := c.NewPointFromXY(1, 2)
				return func(t *testing.T) {
					t.Helper()
					assert.Equal(t, 1., g.X())
					assert.Equal(t, 2., g.Y())
				}
			},
		},
		{
			name: "prepared_geometry",
			newCheck: func(t *testing.T, c *geos.Context) func(*testing.T) {
				t.Helper()
				g := mustNewGeomFromWKT(t, c, "POLYGON ((0 0, 2 0, 2 2, 0 2, 0 0))")
				prepared := g.Prepare()
				owner := weak.Make(g)
				return func(t *testing.T) {
					t.Helper()
					assert.NotZero(t, owner.Value())
					assert.True(t, prepared.ContainsXY(1, 1))
					assert.False(t, prepared.ContainsXY(3, 3))
				}
			},
		},
		{
			name: "adopted_collection_member",
			newCheck: func(t *testing.T, c *geos.Context) func(*testing.T) {
				t.Helper()
				point := c.NewPointFromXY(1, 2)
				collection := c.NewCollection(geos.TypeIDGeometryCollection, []*geos.Geom{point, point})
				point.SetSRID(4326)
				assert.Equal(t, 4326, collection.Geometry(0).SRID())
				owner := weak.Make(collection)
				return func(t *testing.T) {
					t.Helper()
					assert.NotZero(t, owner.Value())
					assert.Equal(t, 1., point.X())
					assert.Equal(t, 2., point.Y())
					assert.Equal(t, 4326, point.SRID())
				}
			},
		},
		{
			name: "cloned_collection_member",
			newCheck: func(t *testing.T, c *geos.Context) func(*testing.T) {
				t.Helper()
				point := c.NewPointFromXY(1, 2)
				collection := c.NewCollection(geos.TypeIDGeometryCollection, []*geos.Geom{point, point})
				cloned := collection.Geometry(1)
				point.SetSRID(4326)
				owner := weak.Make(collection)
				return func(t *testing.T) {
					t.Helper()
					assert.NotZero(t, owner.Value())
					assert.Equal(t, 1., cloned.X())
					assert.Equal(t, 2., cloned.Y())
					assert.Equal(t, 0, cloned.SRID())
				}
			},
		},
		{
			name: "released_collection_member",
			newCheck: func(t *testing.T, c *geos.Context) func(*testing.T) {
				t.Helper()
				collection := c.NewCollection(geos.TypeIDGeometryCollection, []*geos.Geom{
					c.NewPointFromXY(1, 2),
					c.NewPointFromXY(3, 4),
				})
				collected := notifyLifetimeCleanup(collection)
				members := collection.ReleaseCollection()
				assert.Equal(t, 2, len(members))
				assert.Equal(t, 0, collection.NumGeometries())
				member := members[1]
				return func(t *testing.T) {
					t.Helper()
					waitForLifetimeCleanup(t, collected)
					assert.Equal(t, 3., member.X())
					assert.Equal(t, 4., member.Y())
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			collected := exerciseLiveResource(t, tc.newCheck)
			waitForLifetimeCleanup(t, collected)
		})
	}
}

func exerciseLiveResource(t *testing.T, newCheck func(*testing.T, *geos.Context) func(*testing.T)) <-chan struct{} {
	t.Helper()
	check, collected := newLifetimeCheck(t, newCheck)
	for range 5 {
		runtime.GC()
		select {
		case <-collected:
			t.Fatal("context was collected while a resource was still in use")
		default:
		}
		check(t)
	}
	runtime.KeepAlive(check)
	return collected
}

// newLifetimeCheck returns a check that retains only the resource under test.
func newLifetimeCheck(t *testing.T, newCheck func(*testing.T, *geos.Context) func(*testing.T)) (func(*testing.T), <-chan struct{}) {
	t.Helper()
	c := geos.NewContext()
	collected := notifyLifetimeCleanup(c)
	return newCheck(t, c), collected
}

func TestContextLifetimeDuringConcurrentGC(t *testing.T) {
	stop := make(chan struct{})
	stopped := make(chan struct{})
	t.Cleanup(func() {
		close(stop)
		<-stopped
	})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
			}
		}
	}()

	for range 100 {
		collected := exerciseContextDuringGC(t)
		waitForLifetimeCleanup(t, collected)
	}
}

func exerciseContextDuringGC(t *testing.T) <-chan struct{} {
	t.Helper()
	c := geos.NewContext()
	collected := notifyLifetimeCleanup(c)
	for range 16 {
		assert.Equal(t, 1, c.OrientationIndex(0, 0, 1, 0, 0, 1))
		assert.Equal(t, -1, c.OrientationIndex(0, 0, 1, 0, 0, -1))
	}
	return collected
}

func notifyLifetimeCleanup[T any](value *T) <-chan struct{} {
	collected := make(chan struct{})
	runtime.AddCleanup(value, func(done chan struct{}) { close(done) }, collected)
	return collected
}

func waitForLifetimeCleanup(t *testing.T, collected <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		select {
		case <-collected:
			return
		default:
			runtime.Gosched()
		}
	}
	t.Fatal("object remained reachable after its last user was released")
}
