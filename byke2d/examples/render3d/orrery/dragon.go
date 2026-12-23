package main

import (
	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
)

// The clockwork dragon is a chain of joints that follow the head along a closed
// path. Each part of its body is built in the space of the joint it moves with:
// -z is towards the head, y is up.
const (
	spineJoints  = 88
	spineSpacing = 0.08
	dragonLength = spineJoints * spineSpacing

	headJoint = spineJoints
	jawJoint  = headJoint + 1
	// each leg has a joint at the hip and at the knee
	legJoint     = jawJoint + 1
	dragonJoints = legJoint + 2*len(legs)

	upperLeg, lowerLeg = 0.2, 0.19
)

type leg struct {
	spine int
	side  float32
}

var legs = [4]leg{{15, -1}, {15, 1}, {47, -1}, {47, 1}}

// spineRadius of the body at a joint
func spineRadius(joint int) float32 {
	t := float32(joint) / spineJoints
	switch {
	case t < 0.2:
		return lerp(0.085, 0.14, smoothstep(0, 0.2, t))
	case t < 0.5:
		return lerp(0.14, 0.13, smoothstep(0.2, 0.5, t))
	default:
		return lerp(0.13, 0.012, math32.Pow((t-0.5)/0.5, 1.15))
	}
}

// rig is a shape where each vertex moves with one joint
type rig struct {
	shape
	joints []glm.Vec4uh
}

func (r *rig) attach(joint int, part *shape, tr Transform) {
	r.shape.add(part, tr)
	for len(r.joints) < len(r.pos) {
		r.joints = append(r.joints, glm.V4uh(uint16(joint), 0, 0, 0))
	}
}

func (r *rig) mesh() *Mesh {
	weights := make([]glm.Vec4f, len(r.pos))
	for i := range weights {
		weights[i] = glm.V4f(1, 0, 0, 0)
	}
	return r.shape.mesh().
		WithAttributes(VertexAttributeJoints, r.joints).
		WithAttributes(VertexAttributeJointWeights, weights)
}

// smoothNormals averages the normals of the triangles at each vertex
func (s *shape) smoothNormals() *shape {
	clear(s.nrm)
	for i := 0; i < len(s.idx); i += 3 {
		a, b, c := s.idx[i], s.idx[i+1], s.idx[i+2]
		normal := s.pos[b].Sub(s.pos[a]).Cross(s.pos[c].Sub(s.pos[a]))
		for _, k := range []uint32{a, b, c} {
			s.nrm[k] = s.nrm[k].Add(normal)
		}
	}
	for i := range s.nrm {
		s.nrm[i] = s.nrm[i].Normalize()
	}
	return s
}

var (
	dragonRed   = glm.V3f(0.42, 0.018, 0.012)
	dragonDark  = glm.V3f(0.16, 0.01, 0.012)
	dragonGold  = glm.V3f(1, 0.62, 0.22)
	dragonIvory = glm.V3f(0.95, 0.8, 0.55)
)

func rgb(v glm.Vec3f) Color {
	return ColorLinearRGB(v.XYZ())
}

// scale is a plate on a cylinder around the z axis, with its tip towards the tail
func scale(radius, angle, halfWidth, length, lift, point float32, base, tip glm.Vec3f) *shape {
	const across, along = 4, 5

	plate := &shape{}
	for j := range along + 1 {
		v := float32(j) / along
		// the width follows an ogive to the tip
		width := halfWidth
		if v > 1-point {
			t := (v - 1 + point) / point
			width *= math32.Sqrt(max(0, 1-t*t*(0.4+0.6*t)))
		}

		for i := range across + 1 {
			u := 2*float32(i)/across - 1
			sin, cos := math32.Sincos(angle + u*width)
			r := radius + lift*v + 0.007*(1-u*u)*(1-0.5*v)
			plate.vertex(glm.V3f(r*cos, r*sin, (v-0.35)*length), glm.Vec3f{}, glm.V2f(u, v))

			edge := max(smoothstep(0.62, 0.8, v), smoothstep(0.75, 0.95, math32.Abs(u))*smoothstep(0.2, 0.4, v))
			plate.col = append(plate.col, rgb(mix(base, tip, edge)))
		}
	}

	for j := range uint32(along) {
		for i := range uint32(across) {
			a := j*(across+1) + i
			plate.quad(a, a+1, a+across+2, a+across+1)
		}
	}

	return plate.smoothNormals()
}

// section is a cross section of a head
type section struct {
	z, width, top, bottom float32
}

// loft connects sections, from the back (large z) to the front
func loft(sections []section, exponent float32) *shape {
	const around = 28

	// more sections for a smooth surface
	var fine []section
	for i := range len(sections) - 1 {
		get := func(k int) (glm.Vec3f, float32) {
			s := sections[max(0, min(len(sections)-1, k))]
			return glm.V3f(s.width, s.top, s.bottom), s.z
		}
		p0, z0 := get(i - 1)
		p1, z1 := get(i)
		p2, z2 := get(i + 1)
		p3, z3 := get(i + 2)
		for k := range 4 {
			t := float32(k) / 4
			p := catmullRom(p0, p1, p2, p3, t)
			z := catmullRom(glm.V3f(z0, 0, 0), glm.V3f(z1, 0, 0), glm.V3f(z2, 0, 0), glm.V3f(z3, 0, 0), t).X
			fine = append(fine, section{z, max(0, p.X), p.Y, p.Z})
		}
	}
	fine = append(fine, sections[len(sections)-1])

	hull := &shape{}
	for _, s := range fine {
		for k := range around {
			sin, cos := math32.Sincos(2 * pi * float32(k) / around)
			x := math32.Copysign(math32.Pow(math32.Abs(cos), exponent), cos) * s.width
			y := math32.Copysign(math32.Pow(math32.Abs(sin), exponent), sin)
			hull.vertex(glm.V3f(x, lerp(s.bottom, s.top, (y+1)/2), s.z), glm.Vec3f{}, glm.Vec2f{})
		}
	}
	for i := range uint32(len(fine) - 1) {
		for k := range uint32(around) {
			next := (k + 1) % around
			hull.quad(i*around+k, (i+1)*around+k, (i+1)*around+next, i*around+next)
		}
	}
	return hull.smoothNormals()
}

// spike is a curved cone
func spike(points []glm.Vec3f, radius float32) *shape {
	return tube(smooth(points, 5), 8, func(t float32) float32 {
		return radius * (1 - 0.97*t)
	})
}

// fin is a thin blade in the y-z plane, given as (z, y) points
func fin(points []glm.Vec2f, thickness float32) *shape {
	return extrude(points, nil, thickness, thickness*0.4).
		move(NewTransform().WithRotationZ(pi / 2)).
		move(NewTransform().WithRotationY(-pi / 2))
}

func buildDragon() (body, glow, eyes *rig) {
	body, glow, eyes = &rig{}, &rig{}, &rig{}

	red, gold, ivory := rgb(dragonRed), rgb(dragonGold), rgb(dragonIvory)
	none := NewTransform()

	for joint := range spineJoints {
		radius := spineRadius(joint)
		lift := 0.12*radius + 0.004

		// a row of scales, with an open seam below each flank
		const seam = 0.62
		count := 9
		if radius < 0.05 {
			count = 5
		}
		from, to := float32(0.12-seam), float32(pi+seam-0.12)
		width := (to - from) / float32(count)
		for k := range count {
			offset := float32(0.5)
			if joint%2 == 1 {
				if k == count-1 {
					break
				}
				offset = 1
			}
			plate := scale(radius, from+(float32(k)+offset)*width, width*0.56, spineSpacing*2.1, lift, 0.6, mix(dragonDark, dragonRed, 0.3+0.7*radius/0.14), dragonGold)
			body.attach(joint, plate, none)
		}

		// belly
		plate := scale(radius*0.94, -pi/2, pi/2-seam-0.12, spineSpacing*1.5, lift, 0.25, dragonGold.Scale(0.6), dragonGold)
		body.attach(joint, plate, none)

		// the fire inside
		inner := tube([]glm.Vec3f{glm.V3f(0, 0, -spineSpacing*0.62), glm.V3f(0, 0, spineSpacing*0.62)}, 14, constant(radius*0.8))
		glow.attach(joint, inner, none)

		if joint > 1 && joint < spineJoints-2 {
			height := radius*0.55 + 0.02
			if joint%2 == 0 {
				height *= 1.45
			}
			blade := fin(v2(-0.03, 0, 0.04, 0, 0.055, height*0.45, 0.095, height, 0.03, height*0.72), 0.007)
			body.attach(joint, blade.paint(gold), TransformFromXYZ(0, radius*1.02, 0))
		}
	}

	// a tuft at the end of the tail
	for i := range 7 {
		angle := glm.Rad(float32(i-3) * 0.3)
		length := 0.34 - 0.05*math32.Abs(float32(i-3))
		blade := fin(v2(0, -0.01, 0.4*length, -0.035, length, 0.03, 0.45*length, 0.022, 0, 0.01), 0.005)
		body.attach(spineJoints-1, blade.paint(gold), NewTransform().WithRotationX(angle))
	}

	// skull
	skull := loft([]section{
		{0.09, 0.07, 0.07, -0.07},
		{0.03, 0.105, 0.115, -0.07},
		{-0.05, 0.122, 0.135, -0.045},
		{-0.13, 0.112, 0.125, -0.035},
		{-0.19, 0.082, 0.082, -0.035},
		{-0.27, 0.066, 0.058, -0.035},
		{-0.35, 0.066, 0.058, -0.035},
		{-0.4, 0.062, 0.066, -0.036},
		{-0.44, 0.045, 0.05, -0.034},
		{-0.462, 0.012, 0.01, -0.025},
	}, 0.8)
	body.attach(headJoint, skull.paint(red), none)

	jaw := loft([]section{
		{0.03, 0.07, 0, -0.05},
		{-0.03, 0.085, 0.005, -0.055},
		{-0.12, 0.066, 0, -0.045},
		{-0.24, 0.05, 0, -0.036},
		{-0.32, 0.044, 0.004, -0.036},
		{-0.365, 0.01, 0, -0.012},
	}, 0.75)
	body.attach(jawJoint, jaw.paint(red), none)

	// a ridge of plates from the nose to the neck
	for i := range 9 {
		t := float32(i) / 8
		z := lerp(-0.4, 0.02, t)
		top := lerp(0.052, 0.122, smoothstep(0.35, 0.75, t))
		height := lerp(0.018, 0.05, t)
		body.attach(headJoint, fin(v2(-0.028, 0, 0.022, 0, 0.05, height, 0.012, height*0.6), 0.012).paint(gold), TransformFromXYZ(0, top, z))
	}

	// the glow in the mouth
	throat := loft([]section{{0.06, 0.06, 0.01, -0.03}, {-0.1, 0.05, 0.012, -0.02}, {-0.2, 0.02, 0, -0.01}}, 1)
	glow.attach(headJoint, throat, TransformFromXYZ(0, -0.045, 0))

	tongue := spike([]glm.Vec3f{glm.V3f(0, 0.005, -0.05), glm.V3f(0, 0.022, -0.2), glm.V3f(0, 0.012, -0.3), glm.V3f(0, 0.04, -0.37)}, 0.016)
	body.attach(jawJoint, tongue.paint(gold), none)

	for _, side := range []float32{-1, 1} {
		mirrored := func(points ...float32) []glm.Vec3f {
			var out []glm.Vec3f
			for i := 0; i < len(points); i += 3 {
				out = append(out, glm.V3f(points[i]*side, points[i+1], points[i+2]))
			}
			return out
		}

		add := func(joint int, part *shape, color Color) {
			body.attach(joint, part.paint(color), none)
		}

		// antlers
		add(headJoint, spike(mirrored(0.055, 0.11, -0.03, 0.09, 0.19, 0.04, 0.12, 0.24, 0.16, 0.13, 0.35, 0.28, 0.11, 0.43, 0.33), 0.021), gold)
		add(headJoint, spike(mirrored(0.11, 0.22, 0.11, 0.17, 0.28, 0.14, 0.2, 0.37, 0.16), 0.014), gold)
		add(headJoint, spike(mirrored(0.128, 0.3, 0.23, 0.16, 0.32, 0.31, 0.17, 0.38, 0.38), 0.011), gold)

		// brow, cheeks, lips, nostrils
		add(headJoint, spike(mirrored(0.045, 0.07, -0.24, 0.085, 0.112, -0.19, 0.115, 0.13, -0.11, 0.14, 0.17, 0.0), 0.02), gold)
		add(headJoint, tube(smooth(mirrored(0.1, -0.03, -0.02, 0.088, -0.035, -0.15, 0.069, -0.036, -0.27, 0.066, -0.032, -0.38, 0.035, -0.032, -0.45), 6), 8, constant(0.009)), gold)
		add(jawJoint, tube(smooth(mirrored(0.082, 0.002, -0.03, 0.066, 0, -0.14, 0.05, 0, -0.25, 0.042, 0.004, -0.32, 0.015, 0.002, -0.36), 6), 8, constant(0.007)), gold)
		body.attach(headJoint, torus(0.014, 0.006, 16, 8).paint(gold), translation(mirrored(0.036, 0.062, -0.425)[0]).WithRotationX(-0.9))

		eyes.attach(headJoint, sphere(0.024, 16), translation(mirrored(0.088, 0.085, -0.165)[0]))
		body.attach(headJoint, torus(0.025, 0.006, 20, 8).paint(gold), translation(mirrored(0.094, 0.086, -0.17)[0]).WithRotationZ(glm.Rad(-side*1.15)))

		pupil := sphere(1, 12)
		for i, p := range pupil.pos {
			pupil.pos[i] = glm.V3f(p.X*0.006, p.Y*0.019, p.Z*0.007)
		}
		body.attach(headJoint, pupil.paint(ColorLinearRGB(0, 0, 0)), translation(mirrored(0.108, 0.09, -0.174)[0]).WithRotationY(glm.Rad(-side*1.2)))

		// teeth
		for i := range 8 {
			t := float32(i) / 7
			length := 0.022 + 0.004*float32(i%2)
			if i == 6 {
				length = 0.055
			}
			x, z := lerp(0.076, 0.052, t), lerp(-0.14, -0.41, t)
			add(headJoint, spike(mirrored(x, -0.035, z, x*0.98, -0.035-length*0.6, z+0.002, x*0.9, -0.035-length, z+0.01), 0.008), ivory)
			x, z = lerp(0.066, 0.036, t), lerp(-0.12, -0.33, t)
			add(jawJoint, spike(mirrored(x, 0, z, x, length*0.5, z, x*0.95, length*0.9, z+0.006), 0.007), ivory)
		}

		// small scales on the cheeks and the neck
		for row := range 5 {
			for k := range 4 {
				angle := lerp(-0.5, 0.75, (float32(k)+0.5*float32(row%2))/4)
				if side < 0 {
					angle = pi - angle
				}
				plate := scale(0.098+0.004*float32(row%2), angle, 0.24, 0.075, 0.016, 0.7, dragonRed, dragonGold)
				body.attach(headJoint, plate, TransformFromXYZ(0, 0.03, -0.075+0.032*float32(row)))
			}
		}

		// mane and beard
		for i := range 11 {
			t := float32(i) / 10
			sin, cos := math32.Sincos(lerp(1.35, -0.75, t))
			length := 0.3 + 0.1*math32.Sin(float32(i)*2.4)
			at := func(r, z float32) glm.Vec3f { return glm.V3f(side*r*cos, r*sin+0.02, z) }
			color := gold
			if i%2 == 1 {
				color = red
			}
			add(headJoint, spike([]glm.Vec3f{at(0.09, 0.02), at(0.15, 0.09), at(0.19, 0.09+0.5*length), at(0.17+0.25*length, 0.09+length)}, 0.018), color)
		}
		for i := range 4 {
			z := -0.04 - 0.07*float32(i)
			add(jawJoint, spike(mirrored(0.05-0.008*float32(i), -0.04, z, 0.055, -0.1, z+0.03, 0.045, -0.15, z+0.1), 0.01), gold)
		}

		// the whiskers hang on the joints of the neck, so they flow with the body
		whisker := func(length int, start, end glm.Vec3f, radius float32) {
			var previous *shape
			for i := range length {
				t := float32(i) / float32(length-1)
				p := mix(start, end, math32.Sqrt(t))
				p.Y += 0.05 * math32.Sin(t*7)
				ring := &shape{}
				for k := range 7 {
					sin, cos := math32.Sincos(2 * pi * float32(k) / 6)
					normal := glm.V3f(cos, sin, 0)
					ring.vertex(p.Add(normal.Scale(radius*(1-0.9*t))), normal, glm.Vec2f{})
				}
				base := uint32(len(body.pos))
				body.attach(i, ring.paint(gold), none)
				if previous != nil {
					for k := range uint32(6) {
						body.quad(base-7+k, base-7+k+1, base+k+1, base+k)
					}
				}
				previous = ring
			}
		}
		whisker(14, glm.V3f(side*0.06, 0.03, -0.36), glm.V3f(side*0.36, 0.16, 0), 0.0085)
		whisker(9, glm.V3f(side*0.05, -0.05, -0.3), glm.V3f(side*0.26, -0.16, 0), 0.006)
	}

	for i, leg := range legs {
		hip, knee := legJoint+2*i, legJoint+2*i+1
		size := spineRadius(leg.spine) / 0.14

		thigh := lathe(rounded(v2(0, -upperLeg-0.02, 0.026, -upperLeg, 0.034, -0.13, 0.058*size, -0.03, 0.052*size, 0.03, 0, 0.05), 0.02, 3), 18)
		body.attach(hip, thigh.paint(red), none)
		body.attach(hip, torus(0.036, 0.009, 24, 8).paint(gold), TransformFromXYZ(0, -0.125, 0))

		body.attach(knee, sphere(0.036, 16).paint(gold), none)
		shin := lathe(rounded(v2(0, -lowerLeg, 0.02, -lowerLeg, 0.018, -0.12, 0.032, -0.04, 0.02, 0, 0, 0), 0.01, 3), 14)
		body.attach(knee, shin.paint(red), none)
		body.attach(knee, spike([]glm.Vec3f{glm.V3f(0, 0.01, 0.02), glm.V3f(0, 0.03, 0.07), glm.V3f(0, 0.08, 0.12)}, 0.014).paint(gold), none)
		for claw := range 4 {
			sin, cos := math32.Sincos([]float32{-0.55, 0, 0.55, pi}[claw])
			at := func(r, y float32) glm.Vec3f { return glm.V3f(r*sin, -lowerLeg+y, -r*cos) }
			body.attach(knee, spike([]glm.Vec3f{at(0, 0.01), at(0.05, 0.022), at(0.09, 0), at(0.105, -0.035)}, 0.014).paint(gold), none)
		}
	}

	return body, glow, eyes
}

var (
	_ = ValidateComponent[dragonJoint]()
	_ = ValidateComponent[dragonGlow]()
)

type dragonJoint struct {
	Component[dragonJoint]
	Index int
}

// dragonGlow marks the parts that light up when the dragon is awake
type dragonGlow struct {
	Component[dragonGlow]
	Asleep, Awake glm.Vec3f
}

func spawnDragon(commands *Commands) {
	skin := SkinnedMesh{}
	for i := range dragonJoints {
		joint := commands.Spawn(dragonJoint{Index: i}, NewTransform()).Id()
		skin.Joints = append(skin.Joints, joint)
		skin.InverseBind = append(skin.InverseBind, glm.IdentityMat4f())
	}

	body, glow, eyes := buildDragon()
	s := spawner{commands: commands, layer: layerMachine}

	lacquer := metal(1, 1, 1, 0.24)
	lacquer.DoubleSided = true
	s.spawnMesh(body.mesh(), lacquer, NewTransform(), skin)

	fire := plain(0, 0, 0, 1)
	fire.EmissiveExposureWeight = 1
	s.spawnMesh(glow.mesh(), fire, NewTransform(), skin, NotShadowCaster{}, dragonGlow{
		Asleep: glm.V3f(110, 11, 1), Awake: glm.V3f(3400, 640, 53),
	})
	s.spawnMesh(eyes.mesh(), fire, NewTransform(), skin, NotShadowCaster{}, dragonGlow{
		Awake: glm.V3f(2700, 1300, 120),
	})
}
