package geometry_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/alecthomas/assert/v2"

	"github.com/twpayne/go-geos"
	"github.com/twpayne/go-geos/geometry"
)

var (
	_ json.Marshaler   = &geometry.Geometry{}
	_ json.Unmarshaler = &geometry.Geometry{}
)

func TestGeoJSON(t *testing.T) {
	for i, tc := range []struct {
		geom       *geometry.Geometry
		geoJSONStr string
	}{
		{
			geom:       geometry.NewGeometry(geos.NewPoint([]float64{1, 2})),
			geoJSONStr: `{"type":"Point","coordinates":[1,2]}`,
		},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			actualGeoJSON, err := tc.geom.MarshalJSON()
			assert.NoError(t, err)
			assert.Equal(t, tc.geoJSONStr, string(actualGeoJSON))

			var geom geometry.Geometry
			assert.NoError(t, geom.UnmarshalJSON([]byte(tc.geoJSONStr)))
			assert.True(t, tc.geom.Equals(geom.Geom))
		})
	}
}

func TestGeoJSONGeometryCollection(t *testing.T) {
	g := mustNewGeometryFromWKT(t, "GEOMETRYCOLLECTION (POINT (1 2), LINESTRING (3 4, 5 6), POINT (7 8))")
	actual, err := json.Marshal(g)
	assert.NoError(t, err)
	assert.Equal(t, `{"type":"GeometryCollection","geometries":[`+
		`{"type":"Point","coordinates":[1,2]},`+
		`{"type":"LineString","coordinates":[[3,4],[5,6]]},`+
		`{"type":"Point","coordinates":[7,8]}]}`, string(actual))
}

func TestGeoJSONMultiPointEmptyMember(t *testing.T) {
	for _, tc := range []struct {
		wkt      string
		expected string
	}{
		{wkt: "MULTIPOINT (EMPTY, (1 2))", expected: `{"type":"MultiPoint","coordinates":[[1,2]]}`},
		{wkt: "MULTIPOINT ((1 2), EMPTY, (3 4))", expected: `{"type":"MultiPoint","coordinates":[[1,2],[3,4]]}`},
		{wkt: "MULTIPOINT ((1 2), EMPTY)", expected: `{"type":"MultiPoint","coordinates":[[1,2]]}`},
	} {
		t.Run(tc.wkt, func(t *testing.T) {
			actual, err := json.Marshal(mustNewGeometryFromWKT(t, tc.wkt))
			assert.NoError(t, err)
			assert.Equal(t, tc.expected, string(actual))
		})
	}
}
