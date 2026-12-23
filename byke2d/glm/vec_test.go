package glm

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVecJSON(t *testing.T) {
	data, err := json.Marshal(V3f(1, 2.5, -3))
	require.NoError(t, err)
	require.JSONEq(t, `[1, 2.5, -3]`, string(data))

	var v Vec3f
	require.NoError(t, json.Unmarshal(data, &v))
	require.Equal(t, V3f(1, 2.5, -3), v)

	require.Error(t, json.Unmarshal([]byte(`{"X": 1}`), &v))
}

func TestAnyOrthonormalVector(t *testing.T) {
	for _, v := range []Vec3f{
		V3f(1, 0, 0), V3f(0, 1, 0), V3f(0, 0, 1), V3f(0, 0, -1),
		V3f(0.6, 0.8, 0), V3f(1, -2, 3).Normalize(), V3f(-1, 2, -3).Normalize(),
	} {
		o := v.AnyOrthonormalVector()
		require.InDelta(t, 0, v.Dot(o), 1e-6, v)
		require.InDelta(t, 1, o.Length(), 1e-6, v)
	}
}
