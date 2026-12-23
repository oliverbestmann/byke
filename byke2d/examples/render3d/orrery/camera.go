package main

import (
	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
	"github.com/oliverbestmann/byke/byke2d/vyn"
)

type shot struct {
	time             float32
	position, target glm.Vec3f
	fov              float32
}

var shots = []shot{
	{0, glm.V3f(0, 1.6, 6.3), glm.V3f(0, 3.4, 0), 62},
	{7, glm.V3f(2.2, 1.55, 4.6), glm.V3f(0, 2.2, 0), 50},
	{12, glm.V3f(2.6, 1.75, 3.3), glm.V3f(0.1, 0.85, 0.2), 26},
	{17.5, glm.V3f(-2.6, 2.7, 3.9), glm.V3f(0, 2.2, 0), 40},
	{23, glm.V3f(-4.2, 0.7, 2.6), glm.V3f(0, 2.6, 0), 60},
	// the dragon wakes up, climbs, circles the bulb, and comes around the front
	{28, glm.V3f(2.1, 0.6, 3.1), glm.V3f(0.55, 0.3, 1.5), 40},
	{33, glm.V3f(0.6, 1.2, 4.8), glm.V3f(0.8, 1.7, -0.5), 58},
	{38, glm.V3f(-1.5, 1.3, 5.6), glm.V3f(-0.3, 3.5, 0.8), 62},
	{42.5, glm.V3f(1.8, 3, 5.2), glm.V3f(0, 3.1, 0), 52},
	{47, glm.V3f(0.6, 4.4, 5.2), glm.V3f(0.3, 2.4, -0.5), 58},
	{52, glm.V3f(0.8, 2.4, 6), glm.V3f(-1.6, 2.1, 1), 50},
	{56.5, glm.V3f(3.6, 3.2, 4.4), glm.V3f(0.3, 0.9, 0.5), 52},
	{63, glm.V3f(2.4, 1.5, 4.4), glm.V3f(0, 1, 0.6), 48},
}

// tangent of a curve through the points at i-1, i and i+1 with uneven times
func tangent(p0, p1, p2 glm.Vec3f, dt0, dt1 float32) glm.Vec3f {
	v0 := p1.Sub(p0).Scale(1 / dt0)
	v1 := p2.Sub(p1).Scale(1 / dt1)
	return v0.Scale(dt1).Add(v1.Scale(dt0)).Scale(1 / (dt0 + dt1))
}

func hermite(p0, p1, m0, m1 glm.Vec3f, t float32) glm.Vec3f {
	t2, t3 := t*t, t*t*t
	return p0.Scale(2*t3 - 3*t2 + 1).
		Add(m0.Scale(t3 - 2*t2 + t)).
		Add(p1.Scale(3*t2 - 2*t3)).
		Add(m1.Scale(t3 - t2))
}

// shotAt interpolates the camera path, which is a closed loop
func shotAt(time float32) shot {
	count := len(shots)
	get := func(i int) shot {
		s := shots[(i+count)%count]
		s.time += showLength * math32.Floor(float32(i)/float32(count))
		return s
	}

	i := 0
	for i+1 < count && shots[i+1].time <= time {
		i++
	}

	a, b, c, d := get(i-1), get(i), get(i+1), get(i+2)
	dt := c.time - b.time
	t := (time - b.time) / dt

	curve := func(value func(shot) glm.Vec3f) glm.Vec3f {
		m0 := tangent(value(a), value(b), value(c), b.time-a.time, dt)
		m1 := tangent(value(b), value(c), value(d), dt, d.time-c.time)
		return hermite(value(b), value(c), m0.Scale(dt), m1.Scale(dt), t)
	}

	return shot{
		time:     time,
		position: curve(func(s shot) glm.Vec3f { return s.position }),
		target:   curve(func(s shot) glm.Vec3f { return s.target }),
		fov:      lerp(b.fov, c.fov, smoothstep(0, 1, t)),
	}
}

// orbit is the camera position that the user has dragged to
type orbit struct {
	yaw, pitch, distance float32
	// how much the user is in control, zero follows the path
	weight float32
	idle   float32
	cursor glm.Vec2f
}

func cameraSystem(
	vt VirtualTime,
	state *show,
	dragon *dragon,
	keys Keys,
	buttons MouseButtons,
	cursor MouseCursor,
	screen ScreenSize,
	manual *Local[orbit],
	camera Single[struct {
		_          With[mainCamera]
		Transform  *Transform
		Projection *PerspectiveProjection
	}],
) {
	view := shotAt(state.phase())

	// look at the dragon while it flies
	flying := smoothstep(takeOff+1, takeOff+4, state.phase()) * (1 - smoothstep(landing-9, landing-4, state.phase()))
	view.target = mix(view.target, dragon.head.Translation, 0.4*flying)
	user := &manual.Value

	// drag to orbit
	delta := cursor.Vec2f.Sub(user.cursor)
	user.cursor = cursor.Vec2f

	zoom := float32(0)
	if keys.IsPressed(vyn.KeyArrowUp) || keys.IsPressed(vyn.KeyW) {
		zoom--
	}
	if keys.IsPressed(vyn.KeyArrowDown) || keys.IsPressed(vyn.KeyS) {
		zoom++
	}

	dragging := buttons.IsPressed(vyn.MouseButtonLeft) && !buttons.IsJustPressed(vyn.MouseButtonLeft)

	user.idle += vt.DeltaSecs
	if dragging || zoom != 0 {
		user.idle = 0
	}

	target := glm.V3f(0, 2.1, 0)
	if user.weight == 0 {
		// take over from where the path is
		offset := view.position.Sub(target)
		user.distance = offset.Length()
		user.yaw = math32.Atan2(offset.X, offset.Z)
		user.pitch = math32.Asin(offset.Y / user.distance)
	}

	if dragging && screen.Y > 0 {
		user.yaw -= delta.X * 3 / screen.Y
		user.pitch += delta.Y * 3 / screen.Y
	}
	user.pitch = max(-0.35, min(1.1, user.pitch))
	user.distance = max(1.2, min(6.2, user.distance*(1+zoom*vt.DeltaSecs)))

	// go back to the path after a while
	if user.idle < 10 && (user.weight > 0 || user.idle == 0) {
		user.weight = min(1, user.weight+vt.DeltaSecs*2)
	} else {
		user.weight = max(0, user.weight-vt.DeltaSecs/3)
	}

	if user.weight > 0 {
		sinYaw, cosYaw := math32.Sincos(user.yaw)
		sinPitch, cosPitch := math32.Sincos(user.pitch)
		position := target.Add(glm.V3f(sinYaw*cosPitch, sinPitch, cosYaw*cosPitch).Scale(user.distance))
		position.Y = max(0.15, position.Y)

		weight := smoothstep(0, 1, user.weight)
		view.position = mix(view.position, position, weight)
		view.target = mix(view.target, target, weight)
		view.fov = lerp(view.fov, 55, weight)
	}

	// keep the machine in the picture on narrow screens
	fov := glm.DegToRad(view.fov)
	if aspect := screen.X / screen.Y; aspect < 1.3 {
		width := 2 * math32.Atan(math32.Tan(float32(fov)/2)*1.3/aspect)
		fov = glm.Rad(min(width, 1.75))
	}

	*camera.Value.Transform = TransformFromXYZ(view.position.XYZ()).LookingAt(view.target, glm.V3f(0, 1, 0))
	camera.Value.Projection.Fov = fov
}
