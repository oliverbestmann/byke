package main

import (
	"sort"

	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
)

const (
	takeOff = 27
	landing = 63

	// the coil around the pedestal where the dragon sleeps, in degrees
	coilFrom, coilTo = 40, 305
	coilRadius       = 1.72
)

// flightPath is a closed curve: it starts on the coil, goes around and through the
// machine, and ends at the start of the coil.
type flightPath struct {
	points []glm.Vec3f
	// distance along the path for each point
	lengths []float32
	// where the head rests
	start float32
}

func newFlightPath() *flightPath {
	var controls []glm.Vec3f
	add := func(degrees, radius, height float32) {
		controls = append(controls, polar(radius, degrees*pi/180, height))
	}

	const coilSteps = 20
	for i := range coilSteps + 1 {
		add(lerp(coilFrom, coilTo, float32(i)/coilSteps), coilRadius, 0.13)
	}

	for _, p := range [][3]float32{
		// up and once around the machine
		{330, 1.95, 0.22},
		{365, 2.7, 0.75},
		{405, 3.3, 1.6},
		{450, 3.5, 2.5},
		{495, 3.45, 3.2},
		{540, 3.3, 3.8},
		{585, 2.8, 4.3},
		// into the rings, around the bulb
		{630, 1.9, 4.2},
		{680, 1.25, 3.65},
		{740, 1.1, 3.3},
		{800, 1.1, 3.25},
		{860, 1.15, 3.35},
		{920, 1.4, 3.75},
		// out again, down along the bookcases and past the front
		{965, 2.2, 4.3},
		{1005, 3.1, 4.2},
		{1050, 3.7, 3.4},
		{1095, 3.7, 2.5},
		{1140, 3.55, 1.9},
		{1185, 3.6, 1.6},
		{1230, 3.8, 1.8},
		{1275, 3.7, 2.2},
		{1320, 3.5, 2.2},
		{1360, 3.15, 1.7},
		{1395, 2.6, 0.9},
		{1425, 2.05, 0.3},
		{1457, 1.75, 0.14},
	} {
		add(p[0], p[1], p[2])
	}
	controls = append(controls, controls[0])

	path := &flightPath{points: smooth(controls, 24)}

	var length float32
	for i, point := range path.points {
		if i > 0 {
			length += point.Sub(path.points[i-1]).Length()
		}
		path.lengths = append(path.lengths, length)
		if i == coilSteps*24 {
			path.start = length - 0.45
		}
	}

	return path
}

func (p *flightPath) length() float32 {
	return p.lengths[len(p.lengths)-1]
}

func (p *flightPath) at(distance float32) glm.Vec3f {
	length := p.length()
	distance -= length * math32.Floor(distance/length)

	i := sort.Search(len(p.lengths), func(i int) bool { return p.lengths[i] > distance })
	i = max(1, min(i, len(p.points)-1))

	t := (distance - p.lengths[i-1]) / (p.lengths[i] - p.lengths[i-1])
	return mix(p.points[i-1], p.points[i], t)
}

// swim adds the wave that moves the dragon through the air
func (p *flightPath) swim(distance, time float32) glm.Vec3f {
	position := p.at(distance)

	flying := smoothstep(0.3, 1.2, position.Y)
	side := p.at(distance + 0.05).Sub(p.at(distance - 0.05)).Cross(glm.V3f(0, 1, 0)).Normalize()

	wave := math32.Sin(distance*2.9 - time*0.9)
	rise := math32.Sin(distance*2.1 - time*0.7)
	return position.
		Add(side.Scale(0.13 * flying * wave)).
		Add(glm.V3f(0, 0.09*flying*rise, 0))
}

// frame is the transform of a joint: looking along the path and leaning into the curve
func (p *flightPath) frame(distance, time float32) Transform {
	const reach = 0.12
	behind, position, ahead := p.swim(distance-reach, time), p.swim(distance, time), p.swim(distance+reach, time)

	bend := ahead.Add(behind).Sub(position.Scale(2)).Scale(1 / (reach * reach))
	flying := smoothstep(0.3, 1.2, position.Y)
	up := glm.V3f(0, 1, 0).Add(bend.Scale(0.35 * flying))

	return translation(position).LookingTo(ahead.Sub(behind), up)
}

type dragon struct {
	path *flightPath
	head Transform
}

// flightProgress goes from 0 to 1 while the dragon is in the air
func flightProgress(phase float32) float32 {
	t := max(0, min(1, (phase-takeOff)/(landing-takeOff)))
	// accelerate for the first part, slow down in the last
	const ramp = 0.16
	speed := float32(1 / (1 - ramp))
	switch {
	case t < ramp:
		return speed * t * t / (2 * ramp)
	case t > 1-ramp:
		return 1 - speed*(1-t)*(1-t)/(2*ramp)
	default:
		return speed * (t - ramp/2)
	}
}

func dragonSystem(
	state *show,
	dragon *dragon,
	joints Query[struct {
		Joint     dragonJoint
		Transform *Transform
	}],
	glowing Query[struct {
		Glow     dragonGlow
		Material *StandardMaterial
	}],
) {
	if dragon.path == nil {
		dragon.path = newFlightPath()
	}

	phase, time := state.phase(), state.Time
	path := dragon.path
	distance := path.start + path.length()*flightProgress(phase)

	awake := smoothstep(takeOff-3, takeOff-0.5, phase) * (1 - smoothstep(landing+1, landing+4, phase))
	breath := 0.5 + 0.5*math32.Sin(time*1.4)

	spine := func(i int) Transform {
		return path.frame(distance-float32(i)*spineSpacing, time)
	}

	head := path.frame(distance+0.06, time)
	// the head is lifted a bit when the dragon wakes up
	pitch := glm.Rad(0.1*awake + 0.05*awake*math32.Sin(time*1.7))
	yaw := glm.Rad(0.12 * awake * math32.Sin(time*1.1))
	head = within(head, TransformFromXYZ(0, 0.03+0.03*awake, 0).WithRotation(glm.RotationYQuat(yaw).Mul(glm.RotationXQuat(pitch))))
	dragon.head = head

	open := glm.Rad(-0.05 - awake*(0.2+0.12*math32.Sin(time*0.8)))
	jaw := within(head, TransformFromXYZ(0, -0.045, -0.01).WithRotationX(open))

	for item := range joints.Items() {
		switch i := item.Joint.Index; {
		case i < spineJoints:
			*item.Transform = spine(i)
		case i == headJoint:
			*item.Transform = head
		case i == jawJoint:
			*item.Transform = jaw
		default:
			leg := legs[(i-legJoint)/2]
			body := spine(leg.spine)
			radius := spineRadius(leg.spine)

			// folded to the side on the floor, paddling in the air
			flying := smoothstep(0.3, 1.1, body.Translation.Y)
			paddle := math32.Sin(time*2.2 + leg.side*0.9 + float32(leg.spine))

			hip := within(body, TransformFromXYZ(leg.side*radius*0.8, -radius*0.35, 0).WithRotation(
				glm.RotationXQuat(glm.Rad(lerp(-1.35, -0.75+0.3*paddle, flying))).Mul(
					glm.RotationZQuat(glm.Rad(leg.side*lerp(0.75, 0.55, flying))),
				),
			))
			if (i-legJoint)%2 == 1 {
				bend := lerp(2.6, 0.9+0.25*math32.Cos(time*2.2+leg.side*0.9), flying)
				hip = within(hip, TransformFromXYZ(0, -upperLeg, 0).WithRotationX(glm.Rad(-bend)))
			}
			*item.Transform = hip
		}
	}

	for item := range glowing.Items() {
		item.Material.EmissiveScale = mix(item.Glow.Asleep.Scale(0.2+breath), item.Glow.Awake, awake)
	}
}
