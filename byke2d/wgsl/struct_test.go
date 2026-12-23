package wgsl

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"

	"github.com/oliverbestmann/byke/byke2d/glm"
)

func TestStructWriterMat3f(t *testing.T) {
	var w StructWriter
	w.AppendMat3f(glm.Mat3f{{1, 2, 3}, {4, 5, 6}, {7, 8, 9}})
	w.AppendFloat32(10)

	var values []float32
	for chunk := range slices.Chunk(w.Bytes(), 4) {
		values = append(values, math.Float32frombits(binary.LittleEndian.Uint32(chunk)))
	}

	// wgsl pads each column to 16 bytes
	expected := []float32{1, 2, 3, 0, 4, 5, 6, 0, 7, 8, 9, 0, 10, 0, 0, 0}
	if !slices.Equal(values, expected) {
		t.Errorf("expected %v, got %v", expected, values)
	}
}
