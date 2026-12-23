package main

import (
	"math"
	"slices"

	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
)

const pi = math.Pi

// edges sharper than this get a hard shading edge
const creaseCos = 0.8

// shape collects triangles with normals, uvs in meters and optional vertex colors.
type shape struct {
	pos []glm.Vec3f
	nrm []glm.Vec3f
	uv  []glm.Vec2f
	col []Color
	idx []uint32
}

func (s *shape) vertex(pos, nrm glm.Vec3f, uv glm.Vec2f) uint32 {
	s.pos = append(s.pos, pos)
	s.nrm = append(s.nrm, nrm)
	s.uv = append(s.uv, uv)
	return uint32(len(s.pos) - 1)
}

func (s *shape) quad(a, b, c, d uint32) {
	s.idx = append(s.idx, a, b, c, a, c, d)
}

// add appends the other shape, moved by the transform. Scales must be uniform.
func (s *shape) add(other *shape, tr Transform) *shape {
	if len(s.col) > 0 || len(other.col) > 0 {
		s.fillColors()
		other.fillColors()
	}

	base := uint32(len(s.pos))
	mat := tr.Affine3()

	for i := range other.pos {
		s.vertex(mat.Transform3(other.pos[i]), tr.Rotation.Transform(other.nrm[i]), other.uv[i])
	}

	s.col = append(s.col, other.col...)

	for _, i := range other.idx {
		s.idx = append(s.idx, base+i)
	}

	return s
}

func (s *shape) at(x, y, z float32) *shape {
	return s.move(TransformFromXYZ(x, y, z))
}

func (s *shape) move(tr Transform) *shape {
	return new(shape).add(s, tr)
}

func (s *shape) fillColors() {
	for len(s.col) < len(s.pos) {
		s.col = append(s.col, ColorLinearRGB(1, 1, 1))
	}
}

func (s *shape) paint(color Color) *shape {
	s.col = slices.Repeat([]Color{color}, len(s.pos))
	return s
}

func (s *shape) scaleUV(scale float32) *shape {
	for i := range s.uv {
		s.uv[i] = s.uv[i].Scale(scale)
	}
	return s
}

func (s *shape) mesh() *Mesh {
	mesh := MeshOf(s.idx, s.pos).
		WithAttributes(VertexAttributeNormal, s.nrm).
		WithAttributes(VertexAttributeUV, s.uv)

	if len(s.col) > 0 {
		s.fillColors()
		mesh.WithAttributes(VertexAttributeColor, s.col)
	}

	return mesh
}

// texturedMesh also has the tangents that normal maps need
func (s *shape) texturedMesh() *Mesh {
	mesh := s.mesh()
	mesh.ComputeTangents()
	return mesh
}

// rail is one point of a 2d line with a normal on its right side
type rail struct {
	pos    glm.Vec2f
	nrm    glm.Vec2f
	length float32
	// true if no surface connects this point to the next one
	gap bool
}

// rails computes normals for a line, with two points where the line has a crease.
// The line is closed if the first point equals the last one.
func rails(line []glm.Vec2f) []rail {
	n := len(line)
	closed := line[0].Sub(line[n-1]).Length() < 1e-6

	normalOf := func(i int) glm.Vec2f {
		d := line[i+1].Sub(line[i])
		return glm.V2f(d.Y, -d.X).Normalize()
	}

	var out []rail
	var length float32

	for i, p := range line {
		if i > 0 {
			length += p.Sub(line[i-1]).Length()
		}

		var before, after glm.Vec2f

		switch {
		case i > 0 && i < n-1:
			before, after = normalOf(i-1), normalOf(i)
		case closed:
			before, after = normalOf(n-2), normalOf(0)
		case i == 0:
			after = normalOf(0)
			before = after
		default:
			before = normalOf(n - 2)
			after = before
		}

		if before.Dot(after) > creaseCos {
			out = append(out, rail{pos: p, nrm: before.Add(after).Normalize(), length: length})
			continue
		}

		if i > 0 {
			out = append(out, rail{pos: p, nrm: before, length: length, gap: true})
		}

		if i < n-1 {
			out = append(out, rail{pos: p, nrm: after, length: length})
		}
	}

	return out
}

// lathe turns a profile of (radius, y) points around the y axis. A profile that
// goes up has its outside away from the axis.
func lathe(profile []glm.Vec2f, segments int) *shape {
	return latheArc(profile, segments, 0, 2*pi)
}

// latheArc turns a profile only from angle a to angle b, without end caps.
func latheArc(profile []glm.Vec2f, segments int, a, b float32) *shape {
	s := &shape{}
	line := rails(profile)

	var radius float32
	for _, p := range profile {
		radius = max(radius, p.X)
	}

	for i := range segments + 1 {
		f := float32(i) / float32(segments)
		angle := a + (b-a)*f

		for _, r := range line {
			s.vertex(
				polar(r.pos.X, angle, r.pos.Y),
				polar(r.nrm.X, angle, r.nrm.Y),
				glm.V2f(f*(b-a)*radius, -r.length),
			)
		}
	}

	n := uint32(len(line))
	for i := range uint32(segments) {
		for k := range n - 1 {
			if line[k].gap {
				continue
			}
			p := i*n + k
			s.quad(p, p+n, p+n+1, p+1)
		}
	}

	return s
}

// polar returns a point at an angle around the y axis. The angle grows
// counterclockwise when seen from above, like glm.RotationYQuat.
func polar(radius, angle, y float32) glm.Vec3f {
	sin, cos := math32.Sincos(angle)
	return glm.V3f(radius*cos, y, -radius*sin)
}

// v2 builds a list of points from x, y pairs
func v2(values ...float32) []glm.Vec2f {
	var points []glm.Vec2f
	for i := 0; i < len(values); i += 2 {
		points = append(points, glm.V2f(values[i], values[i+1]))
	}
	return points
}

func closed(points []glm.Vec2f) []glm.Vec2f {
	return append(slices.Clone(points), points[0])
}

// rounded replaces the corners of a line with small arcs. This is what makes edges
// of metal parts catch the light.
func rounded(line []glm.Vec2f, radius float32, steps int) []glm.Vec2f {
	n := len(line)
	isClosed := line[0].Sub(line[n-1]).Length() < 1e-6

	var out []glm.Vec2f
	for i, p := range line {
		prev, next := i-1, i+1

		if i == 0 || i == n-1 {
			if !isClosed {
				out = append(out, p)
				continue
			}
			if i == n-1 {
				break
			}
			prev = n - 2
		}

		in := line[prev].Sub(p)
		to := line[next].Sub(p)

		cut := min(radius, in.Length()*0.49, to.Length()*0.49)
		a := p.Add(in.Normalize().Scale(cut))
		b := p.Add(to.Normalize().Scale(cut))

		for k := range steps + 1 {
			t := float32(k) / float32(steps)
			// quadratic bezier with the corner as its control point
			q := a.Scale((1 - t) * (1 - t)).Add(p.Scale(2 * t * (1 - t))).Add(b.Scale(t * t))
			out = append(out, q)
		}
	}

	if isClosed {
		out = append(out, out[0])
	}

	return out
}

func area(points []glm.Vec2f) float32 {
	var sum float32
	for i, p := range points {
		q := points[(i+1)%len(points)]
		sum += p.X*q.Y - q.X*p.Y
	}
	return sum / 2
}

// extrude builds a plate from a 2d outline with holes. The outline is seen from
// above (x right, y away from the viewer), the plate is centered around y = 0.
func extrude(outline []glm.Vec2f, holes [][]glm.Vec2f, thickness, bevel float32) *shape {
	s := &shape{}

	// material is always on the left side of a line
	if area(outline) < 0 {
		outline = slices.Clone(outline)
		slices.Reverse(outline)
	}

	lines := [][]glm.Vec2f{outline}
	for _, hole := range holes {
		if area(hole) > 0 {
			hole = slices.Clone(hole)
			slices.Reverse(hole)
		}
		lines = append(lines, hole)
	}

	half := thickness / 2

	var inner [][]glm.Vec2f
	for _, line := range lines {
		inner = append(inner, inset(line, bevel))

		var top, bottom []uint32
		add := func(r rail) {
			nrm := glm.V3f(r.nrm.X, 0, -r.nrm.Y)
			at := func(y float32) glm.Vec3f { return glm.V3f(r.pos.X, y, -r.pos.Y) }
			bottom = append(bottom, s.vertex(at(bevel-half), nrm, glm.V2f(r.length, 0)))
			top = append(top, s.vertex(at(half-bevel), nrm, glm.V2f(r.length, thickness)))
		}

		points := rails(closed(line))
		for _, r := range points {
			add(r)
		}

		for i := range len(points) - 1 {
			if !points[i].gap {
				s.quad(bottom[i], bottom[i+1], top[i+1], top[i])
			}
		}
	}

	if bevel > 0 {
		for i, line := range lines {
			s.bevelRing(line, inner[i], half-bevel, half, 1)
			s.bevelRing(line, inner[i], bevel-half, -half, -1)
		}
	}

	face := Polygon(inner[0], inner[1:]...)
	points, triangles := face.Vertices(), face.Indices()

	for _, up := range []float32{1, -1} {
		base := uint32(len(s.pos))
		for _, p := range points {
			s.vertex(glm.V3f(p.X, up*half, -p.Y), glm.V3f(0, up, 0), glm.V2f(p.X, p.Y))
		}

		for i := 0; i < len(triangles); i += 3 {
			a, b, c := triangles[i], triangles[i+1], triangles[i+2]
			ccw := points[b].Sub(points[a]).Cross(points[c].Sub(points[a])).Z > 0
			if ccw != (up > 0) {
				b, c = c, b
			}
			s.idx = append(s.idx, base+a, base+b, base+c)
		}
	}

	return s
}

// bevelRing connects the side wall with the smaller flat face
func (s *shape) bevelRing(outer, inner []glm.Vec2f, outerY, innerY, up float32) {
	n := len(outer)
	for i := range n {
		k := (i + 1) % n
		d := outer[k].Sub(outer[i])
		side := glm.V2f(d.Y, -d.X).Normalize()
		nrm := glm.V3f(side.X, up, -side.Y).Normalize()

		a := s.vertex(glm.V3f(outer[i].X, outerY, -outer[i].Y), nrm, outer[i])
		b := s.vertex(glm.V3f(outer[k].X, outerY, -outer[k].Y), nrm, outer[k])
		c := s.vertex(glm.V3f(inner[k].X, innerY, -inner[k].Y), nrm, inner[k])
		e := s.vertex(glm.V3f(inner[i].X, innerY, -inner[i].Y), nrm, inner[i])

		if up > 0 {
			s.quad(a, b, c, e)
		} else {
			s.quad(a, e, c, b)
		}
	}
}

// inset moves a line into the material on its left side
func inset(line []glm.Vec2f, distance float32) []glm.Vec2f {
	if distance == 0 {
		return line
	}

	n := len(line)
	out := make([]glm.Vec2f, n)
	for i, p := range line {
		in := p.Sub(line[(i+n-1)%n]).Normalize()
		to := line[(i+1)%n].Sub(p).Normalize()
		a := glm.V2f(-in.Y, in.X)
		b := glm.V2f(-to.Y, to.X)
		mid := a.Add(b)
		// miter length, limited at sharp corners
		out[i] = p.Add(mid.Scale(distance / max(0.4, mid.Dot(a))))
	}

	return out
}

func rect(width, height float32) []glm.Vec2f {
	w, h := width/2, height/2
	return v2(-w, -h, w, -h, w, h, -w, h)
}

// box is a block with rounded edges, centered around the origin
func box(width, height, depth, bevel float32) *shape {
	outline := rect(width, depth)
	if bevel > 0 {
		outline = rounded(closed(outline), bevel, 2)
		outline = outline[:len(outline)-1]
	}
	return extrude(outline, nil, height, bevel)
}

func ellipse(rx, ry float32, segments int) []glm.Vec2f {
	var points []glm.Vec2f
	for i := range segments {
		sin, cos := math32.Sincos(2 * pi * float32(i) / float32(segments))
		points = append(points, glm.V2f(rx*cos, ry*sin))
	}
	return points
}

func sphere(radius float32, segments int) *shape {
	var profile []glm.Vec2f
	for i := range segments/2 + 1 {
		sin, cos := math32.Sincos(pi * float32(i) / float32(segments/2))
		profile = append(profile, glm.V2f(radius*sin, -radius*cos))
	}
	return lathe(profile, segments)
}

// globe is a sphere for a texture with a map of the whole surface
func globe(radius float32, segments int) *shape {
	ball := sphere(radius, segments)
	for i := range ball.uv {
		ball.uv[i].X /= 2 * pi * radius
		ball.uv[i].Y = 1 + ball.uv[i].Y/(pi*radius)
	}
	return ball
}

// torus is a ring around the y axis
func torus(radius, tube float32, segments, sides int) *shape {
	profile := closed(ellipse(tube, tube, sides))
	for i := range profile {
		profile[i].X += radius
	}
	return lathe(profile, segments)
}

// gear is a wheel around the y axis with one tooth centered at +x
func gear(teeth int, module, thickness float32, spokes int, bore float32) *shape {
	pitch := float32(teeth) * module / 2
	step := 2 * pi / float32(teeth)

	at := func(radius, angle float32) glm.Vec2f {
		sin, cos := math32.Sincos(angle)
		return glm.V2f(radius*cos, radius*sin)
	}

	var outline []glm.Vec2f
	for i := range teeth {
		center := float32(i) * step
		outline = append(
			outline,
			at(pitch-1.2*module, center-0.31*step),
			at(pitch-0.1*module, center-0.24*step),
			at(pitch+0.5*module, center-0.18*step),
			at(pitch+0.95*module, center-0.10*step),
			at(pitch+0.95*module, center+0.10*step),
			at(pitch+0.5*module, center+0.18*step),
			at(pitch-0.1*module, center+0.24*step),
			at(pitch-1.2*module, center+0.31*step),
		)
	}

	holes := [][]glm.Vec2f{ellipse(bore, bore, 24)}
	if spokes > 0 {
		inner, outer := max(bore*1.7, pitch*0.2), pitch-4*module
		holes = append(holes, spokeHoles(spokes, inner, outer, max(2.5*module, pitch*0.09))...)
	}

	return extrude(outline, holes, thickness, module*0.12)
}

// spokeHoles returns the rounded openings between the spokes of a wheel
func spokeHoles(spokes int, inner, outer, width float32) [][]glm.Vec2f {
	var holes [][]glm.Vec2f
	step := 2 * pi / float32(spokes)

	for i := range spokes {
		start := float32(i) * step
		in := math32.Asin(width / 2 / inner)
		out := math32.Asin(width / 2 / outer)

		const arc = 10
		var hole []glm.Vec2f
		for k := range arc + 1 {
			sin, cos := math32.Sincos(start + out + (step-2*out)*float32(k)/arc)
			hole = append(hole, glm.V2f(outer*cos, outer*sin))
		}
		for k := range arc/2 + 1 {
			sin, cos := math32.Sincos(start + step - in - (step-2*in)*float32(k)/(arc/2))
			hole = append(hole, glm.V2f(inner*cos, inner*sin))
		}

		hole = rounded(closed(hole), width*0.6, 3)
		holes = append(holes, hole[:len(hole)-1])
	}

	return holes
}

// tube sweeps a circle along a line. The radius depends on the position along the
// line, from 0 to 1.
func tube(points []glm.Vec3f, sides int, radius func(t float32) float32) *shape {
	s := &shape{}
	n := len(points)

	isClosed := points[0].Sub(points[n-1]).Length() < 1e-5

	tangentAt := func(i int) glm.Vec3f {
		a, b := max(i-1, 0), min(i+1, n-1)
		if isClosed && (i == 0 || i == n-1) {
			a, b = n-2, 1
		}
		return points[b].Sub(points[a]).Normalize()
	}

	tangent := tangentAt(0)
	normal := tangent.AnyOrthonormalVector()

	var length float32
	for i, p := range points {
		next := tangentAt(i)
		normal = glm.QuatFromRotationArc(tangent, next).Transform(normal)
		tangent = next
		binormal := tangent.Cross(normal)

		if i > 0 {
			length += p.Sub(points[i-1]).Length()
		}

		r := radius(float32(i) / float32(n-1))
		for k := range sides + 1 {
			f := float32(k) / float32(sides)
			sin, cos := math32.Sincos(2 * pi * f)
			dir := normal.Scale(cos).Add(binormal.Scale(sin))
			s.vertex(p.Add(dir.Scale(r)), dir, glm.V2f(length, f*2*pi*r))
		}
	}

	m := uint32(sides + 1)
	for i := range uint32(n - 1) {
		for k := range uint32(sides) {
			a := i*m + k
			s.quad(a, a+1, a+m+1, a+m)
		}
	}

	return s
}

func constant(value float32) func(float32) float32 {
	return func(float32) float32 { return value }
}

// smooth returns points on a Catmull-Rom curve through all control points
func smooth(controls []glm.Vec3f, steps int) []glm.Vec3f {
	var out []glm.Vec3f

	n := len(controls)
	for i := range n - 1 {
		p0, p1 := controls[max(i-1, 0)], controls[i]
		p2, p3 := controls[i+1], controls[min(i+2, n-1)]
		for k := range steps {
			out = append(out, catmullRom(p0, p1, p2, p3, float32(k)/float32(steps)))
		}
	}

	return append(out, controls[n-1])
}

func catmullRom(p0, p1, p2, p3 glm.Vec3f, t float32) glm.Vec3f {
	a := p1.Scale(2)
	b := p2.Sub(p0).Scale(t)
	c := p0.Scale(2).Sub(p1.Scale(5)).Add(p2.Scale(4)).Sub(p3).Scale(t * t)
	d := p1.Scale(3).Sub(p0).Sub(p2.Scale(3)).Add(p3).Scale(t * t * t)
	return a.Add(b).Add(c).Add(d).Scale(0.5)
}

// smoothstep and lerp work like in shaders
func smoothstep(a, b, x float32) float32 {
	t := max(0, min(1, (x-a)/(b-a)))
	return t * t * (3 - 2*t)
}

func lerp(a, b, t float32) float32 {
	return a + (b-a)*t
}

func mix(a, b glm.Vec3f, t float32) glm.Vec3f {
	return a.Scale(1 - t).Add(b.Scale(t))
}

func translation(v glm.Vec3f) Transform {
	return TransformFromXYZ(v.XYZ())
}

// within places something relative to a parent without a scale
func within(parent, local Transform) Transform {
	tr := translation(parent.Translation.Add(parent.Rotation.Transform(local.Translation)))
	return tr.WithRotation(parent.Rotation.Mul(local.Rotation))
}
