package main

import (
	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
)

const (
	bulbHeight = 2.35
	deckHeight = 0.62
)

// clockwork is the state of the drive
type clockwork struct {
	// Angle that the drive shaft has turned so far
	Angle float32
	// Speed in radians per second
	Speed float32
}

var (
	_ = ValidateComponent[turning]()
	_ = ValidateComponent[tilting]()
	_ = ValidateComponent[governorArm]()
)

// turning rotates something around its y axis, geared to the drive shaft
type turning struct {
	Component[turning]
	Ratio float32
	Phase float32
}

// tilting swings an armillary ring around the axis of its pivots
type tilting struct {
	Component[tilting]
	Ratio, Phase, Amount float32
}

// governorArm swings outwards with the speed of the drive
type governorArm struct {
	Component[governorArm]
	Side float32
}

func turnMachineSystem(
	drive *clockwork,
	turningQuery Query[struct {
		Turning   turning
		Transform *Transform
	}],
	tiltingQuery Query[struct {
		Tilting   tilting
		Transform *Transform
	}],
	governorQuery Query[struct {
		Arm       governorArm
		Transform *Transform
	}],
) {
	for item := range turningQuery.Items() {
		angle := item.Turning.Phase + item.Turning.Ratio*drive.Angle
		item.Transform.Rotation = glm.RotationYQuat(glm.Rad(angle))
	}

	for item := range tiltingQuery.Items() {
		angle := item.Tilting.Amount * math32.Sin(item.Tilting.Phase+item.Tilting.Ratio*drive.Angle)
		item.Transform.Rotation = glm.RotationXQuat(glm.Rad(angle))
	}

	for item := range governorQuery.Items() {
		angle := lerp(0.35, 1.15, min(1, drive.Speed/fullSpeed))
		item.Transform.Rotation = glm.RotationZQuat(glm.Rad(angle * item.Arm.Side))
	}
}

// meshPhase returns the phase of a gear that is turned by another gear, so that
// their teeth interlock. The driven gear is in the given direction.
func meshPhase(driverTeeth, drivenTeeth int, direction, driverPhase float32) float32 {
	ratio := float32(driverTeeth) / float32(drivenTeeth)
	return direction + pi + pi/float32(drivenTeeth) + (direction-driverPhase)*ratio
}

type planet struct {
	// orbit and size in meters
	orbit, radius float32
	// teeth of the gear in the center, and of the gear on the arbor that turns it
	teeth, driver int
	// start position on the orbit
	phase float32
}

const gearModule = 0.01

// The teeth of each pair add up to 124, so that all gears fit the same arbors
var planets = []planet{
	{orbit: 0.42, radius: 0.036, teeth: 64, driver: 60, phase: 0.4},   // mercury
	{orbit: 0.62, radius: 0.058, teeth: 80, driver: 44, phase: 2.2},   // venus
	{orbit: 0.87, radius: 0.075, teeth: 90, driver: 34, phase: 4.9},   // earth
	{orbit: 1.13, radius: 0.052, teeth: 100, driver: 24, phase: 3.5},  // mars
	{orbit: 1.47, radius: 0.150, teeth: 110, driver: 14, phase: 5.55}, // jupiter
	{orbit: 1.86, radius: 0.120, teeth: 115, driver: 9, phase: 3.95},  // saturn
}

const arborDistance = 124 * gearModule / 2

// height of the gears for a planet, the outermost is at the bottom
func gearHeight(index int) float32 {
	return deckHeight + 0.05 + float32(len(planets)-1-index)*0.034
}

func armHeight(index int) float32 {
	return 1.62 - float32(index)*0.095
}

func spawnMachine(commands *Commands, pal *palette, assets *Assets) {
	s := spawner{commands: commands, layer: layerMachine}

	spawnPedestal(s, pal)
	spawnGears(s, pal)
	spawnPlanets(s, pal, assets)
	spawnRings(s, pal)
	spawnBulb(s, pal)
}

func spawnPedestal(s spawner, pal *palette) {
	wood := lathe(rounded(v2(
		0, 0, 1.28, 0, 1.28, 0.09, 1.2, 0.11, 1.17, 0.16, 1.07, 0.2,
		1.02, 0.22, 1.02, 0.5, 1.06, 0.53, 1.1, 0.56, 1.1, 0.6, 1.0, 0.6,
	), 0.01, 3), 128)
	s.spawn(wood.scaleUV(0.9), pal.Wood, NewTransform())

	brass := torus(1.21, 0.014, 160, 10).at(0, 0.115, 0)
	brass.add(torus(1.03, 0.012, 160, 10), TransformFromXYZ(0, 0.235, 0))
	brass.add(torus(1.03, 0.012, 160, 10), TransformFromXYZ(0, 0.495, 0))
	brass.add(lathe(rounded(v2(1.11, 0.6, 1.11, 0.625, 1.06, 0.635, 1.03, 0.62), 0.006, 3), 160), NewTransform())

	// studs and vertical bars around the drum
	stud := sphere(0.014, 12)
	for i := range 72 {
		tr := polar(1.085, 2*pi*float32(i)/72, 0.635)
		brass.add(stud, TransformFromXYZ(tr.XYZ()))
	}
	for i := range 24 {
		if i == 18 {
			continue // the dial is here
		}
		bar := box(0.03, 0.24, 0.02, 0.006)
		if i%2 == 1 {
			bar = lathe(v2(0, 0, 0.055, 0, 0.055, 0.008, 0.035, 0.014, 0.03, 0.008, 0.015, 0.018, 0, 0.022), 20).
				move(NewTransform().WithRotationX(pi / 2))
		}
		brass.add(bar, inBay(2*pi*float32(i)/24, 1.022, 0.365).RotateY(pi))
	}
	s.spawn(brass, pal.Brass, NewTransform())

	deck := lathe(v2(1.04, deckHeight, 0, deckHeight), 96)
	s.spawn(deck, pal.DarkBrass, NewTransform())

	engraving := &shape{}
	for i := range 180 {
		length := float32(0.02)
		if i%15 == 0 {
			length = 0.045
		}
		angle := 2 * pi * float32(i) / 180
		engraving.add(sector(1.015-length, 1.015, angle-0.002, angle+0.002, 1), TransformFromXYZ(0, deckHeight+0.001, 0))
	}
	for _, radius := range []float32{0.965, 1.02} {
		engraving.add(plate(ellipse(radius+0.002, radius+0.002, 128), ellipse(radius, radius, 128)), TransformFromXYZ(0, deckHeight+0.001, 0))
	}
	s.spawn(engraving, pal.Gold, NewTransform())

	spawnDial(s, pal)
}

// spawnDial adds a clock face at the front of the pedestal
func spawnDial(s spawner, pal *palette) {
	front := inBay(3*pi/2, 1.02, 0.365).RotateY(pi)
	front.Rotation = front.Rotation.Mul(glm.RotationXQuat(pi / 2))
	at := func(y float32) Transform {
		tr := front
		tr.Translation = tr.Translation.Add(glm.V3f(0, 0, y))
		return tr
	}

	bezel := lathe(rounded(v2(0.17, 0, 0.17, 0.035, 0.155, 0.045, 0.142, 0.03, 0.142, 0), 0.005, 3), 64)
	s.spawn(bezel, pal.Brass, at(0))

	face := lathe(v2(0.145, 0.02, 0, 0.024), 64)
	s.spawn(face, plain(0.85, 0.8, 0.68, 0.2), at(0))

	marks := &shape{}
	for i := range 60 {
		inner := float32(0.13)
		if i%5 == 0 {
			inner = 0.112
		}
		angle := 2 * pi * float32(i) / 60
		marks.add(sector(inner, 0.137, angle-0.008, angle+0.008, 1), NewTransform())
	}
	s.spawn(marks, pal.Black, at(0.0235))

	hand := func(length, width float32) *shape {
		return extrude(v2(-0.02, -width, length*0.7, -width*1.6, length, 0, length*0.7, width*1.6, -0.02, width), nil, 0.003, 0.0005)
	}

	// clock hands turn clockwise
	for i, ratio := range []float32{-0.5, -6} {
		pivot := s.commands.Spawn(at(0.028+0.005*float32(i)), InheritVisibility).Id()
		mesh := hand(0.075+0.045*float32(i), 0.005-0.0015*float32(i))
		s.spawn(mesh, pal.Black, NewTransform(), turning{Ratio: ratio, Phase: 1}, ChildOf{Parent: pivot})
	}
}

func spawnGears(s spawner, pal *palette) {
	const thickness = 0.022
	materials := []StandardMaterial{pal.Brass, pal.Copper, pal.Brass, pal.Steel, pal.Brass, pal.Copper}

	arbors := []float32{3.75, 5.85, 1.5}

	for i, p := range planets {
		y := gearHeight(i)

		// all gears on the first arbor start at phase zero, everything else follows
		center := meshPhase(p.driver, p.teeth, arbors[0]+pi, 0)
		ratio := float32(p.driver) / float32(p.teeth)

		wheel := gear(p.teeth, gearModule, thickness, 5+i%2, 0.04+0.006*float32(i))
		s.spawn(wheel, materials[i], TransformFromXYZ(0, y, 0), turning{Ratio: ratio, Phase: center})

		// spokes only fit larger gears
		spokes := 0
		if p.driver >= 34 {
			spokes = 5
		}
		pinion := gear(p.driver, gearModule, thickness*1.15, spokes, 0.016)

		for k, direction := range arbors {
			phase := float32(0)
			if k > 0 {
				phase = meshPhase(p.teeth, p.driver, direction, center)
			}
			position := polar(arborDistance, direction, y)
			s.spawn(pinion, materials[(i+1+k)%len(materials)], TransformFromXYZ(position.XYZ()), turning{Ratio: -1, Phase: phase})
		}
	}

	top := gearHeight(0)
	for _, direction := range arbors {
		shaft := lathe(rounded(v2(
			0, 0, 0.07, 0, 0.07, 0.015, 0.03, 0.022, 0.016, 0.03,
			0.016, top-deckHeight+0.03, 0.024, top-deckHeight+0.035, 0.024, top-deckHeight+0.05, 0.012, top-deckHeight+0.06, 0, top-deckHeight+0.075,
		), 0.003, 2), 24)
		position := polar(arborDistance, direction, deckHeight)
		s.spawn(shaft, pal.Steel, TransformFromXYZ(position.XYZ()))
	}

	spawnGovernor(s, pal, arbors[1])
}

// spawnGovernor adds the regulator with two balls that swing out with the speed
func spawnGovernor(s spawner, pal *palette, arbor float32) {
	const teeth = 14
	driver := planets[0]
	direction := arbor + 1.5

	center := meshPhase(driver.driver, driver.teeth, 3.75+pi, 0)
	phase := meshPhase(driver.teeth, driver.driver, arbor, center)

	position := polar(arborDistance, arbor, 0).
		Add(polar(float32(driver.driver+teeth)*gearModule/2, direction, 0))

	pivot := s.commands.Spawn(
		TransformFromXYZ(position.X, gearHeight(0), position.Z),
		InheritVisibility,
		turning{
			Ratio: float32(driver.driver) / teeth,
			Phase: meshPhase(driver.driver, teeth, direction, phase),
		},
	).Id()
	child := ChildOf{Parent: pivot}

	s.spawn(gear(teeth, gearModule, 0.025, 0, 0.008), pal.Steel, NewTransform(), child)

	bottom := deckHeight - gearHeight(0)
	shaft := lathe(rounded(v2(
		0, bottom, 0.04, bottom, 0.04, bottom+0.012, 0.009, bottom+0.02,
		0.009, 0.23, 0.022, 0.235, 0.022, 0.26, 0.008, 0.27, 0, 0.285,
	), 0.003, 2), 20)
	s.spawn(shaft, pal.Brass, NewTransform(), child)

	arm := tube([]glm.Vec3f{glm.V3f(0, 0, 0), glm.V3f(0, -0.15, 0)}, 8, constant(0.0045))
	arm.add(sphere(0.026, 20), TransformFromXYZ(0, -0.155, 0))
	for _, side := range []float32{1, -1} {
		s.spawn(arm, pal.Brass, TransformFromXYZ(side*0.014, 0.245, 0), governorArm{Side: side}, child)
	}
}

// scroll is a spiral that starts in the direction of +x
func scroll(size float32, turns float32, thickness float32) *shape {
	var points []glm.Vec3f
	const steps = 40
	for i := range steps + 1 {
		t := float32(i) / steps
		sin, cos := math32.Sincos(t * turns * 2 * pi)
		r := size * math32.Pow(1-t*0.85, 1.4)
		points = append(points, glm.V3f(r*sin, size-r*cos, 0))
	}
	s := tube(points, 8, func(t float32) float32 { return thickness * lerp(1, 0.6, t) })
	return s.add(sphere(thickness*1.8, 10), TransformFromXYZ(points[steps].XYZ()))
}

func spawnPlanets(s spawner, pal *palette, assets *Assets) {
	for i, p := range planets {
		y := armHeight(i)
		sleeve := 0.024 + 0.0075*float32(i)

		pivot := s.commands.Spawn(
			NewTransform(),
			InheritVisibility,
			turning{Ratio: float32(p.driver) / float32(p.teeth), Phase: p.phase},
		).Id()
		child := ChildOf{Parent: pivot}

		// a sleeve around the inner sleeves, down to the gear
		arm := lathe(rounded(v2(
			sleeve, gearHeight(i), sleeve, y-0.035, sleeve+0.014, y-0.028,
			sleeve+0.014, y+0.022, sleeve+0.004, y+0.03, sleeve-0.008, y+0.03,
		), 0.003, 2), 32)

		cup := bulbHeight - p.radius
		thickness := 0.0085 + 0.0012*float32(i)
		path := smooth([]glm.Vec3f{
			glm.V3f(sleeve, y, 0),
			glm.V3f(p.orbit*0.45, y-0.012, 0),
			glm.V3f(p.orbit-0.07, y, 0),
			glm.V3f(p.orbit-0.012, y+0.05, 0),
			glm.V3f(p.orbit, y+0.16, 0),
			glm.V3f(p.orbit, cup-0.03, 0),
		}, 8)
		arm.add(tube(path, 12, func(t float32) float32 { return thickness * lerp(1.25, 0.6, t) }), NewTransform())
		arm.add(lathe(rounded(v2(
			0, -0.05, 0.007, -0.05, 0.012, -0.03, 0.008, -0.02, 0.022, -0.002, 0.02, 0.002, 0, 0.002,
		), 0.002, 2), 20), TransformFromXYZ(p.orbit, cup-0.002, 0))

		size := 0.03 + 0.008*float32(i)
		arm.add(scroll(size, 1.6, thickness*0.6), TransformFromXYZ(p.orbit-0.08-size, y, 0))
		arm.add(scroll(size, 1.6, thickness*0.6).move(NewTransform().WithRotationY(pi)), TransformFromXYZ(sleeve+0.04+size, y, 0))

		// counterweight
		tail := 0.2 + 0.055*float32(i)
		arm.add(tube([]glm.Vec3f{glm.V3f(-sleeve, y, 0), glm.V3f(-tail, y, 0)}, 10, constant(thickness)), NewTransform())
		weight := lathe(rounded(v2(0, -0.05, 0.012, -0.045, 0.02, -0.03, 0.036, -0.01, 0.036, 0.015, 0.02, 0.03, 0.012, 0.045, 0, 0.05), 0.004, 2), 28)
		arm.add(weight, TransformFromXYZ(-tail, y, 0).WithRotationZ(pi/2))

		s.spawn(arm, pal.Brass, NewTransform(), child)

		// everything at the end of the arm turns faster than the arm itself
		center := TransformFromXYZ(p.orbit, bulbHeight, 0)
		body := s.commands.Spawn(center, InheritVisibility, child, turning{Ratio: 2.2 + 0.4*float32(i%3)}).Id()
		spawnPlanet(s, pal, assets, i, p.radius, ChildOf{Parent: body})
	}

	// the fixed rod that carries the bulb
	rod := lathe(v2(0.014, deckHeight, 0.014, bulbHeight-0.3), 24)
	s.spawn(rod, pal.Steel, NewTransform())
}

func spawnPlanet(s spawner, pal *palette, assets *Assets, index int, radius float32, child ChildOf) {
	banded := func(colors []Color, frequency float32) *shape {
		ball := sphere(radius, 64)
		ball.fillColors()
		for i, p := range ball.pos {
			wave := p.Y/radius*frequency + 0.12*math32.Sin(8*math32.Atan2(p.Z, p.X)+p.Y/radius*14)
			band := int(math32.Floor(wave)) % len(colors)
			ball.col[i] = colors[(band+len(colors))%len(colors)]
		}
		return ball
	}

	moon := func(distance, size, height, ratio, phase float32, material StandardMaterial) {
		pivot := s.commands.Spawn(NewTransform(), InheritVisibility, child, turning{Ratio: ratio, Phase: phase}).Id()
		wire := tube(smooth([]glm.Vec3f{
			glm.V3f(0, -radius-0.02, 0),
			glm.V3f(distance*0.6, -radius-0.022, 0),
			glm.V3f(distance, height-size-0.02, 0),
			glm.V3f(distance, height-size, 0),
		}, 6), 6, constant(0.0025))
		s.spawn(wire, pal.Brass, NewTransform(), ChildOf{Parent: pivot})
		s.spawn(sphere(size, 24), material, TransformFromXYZ(distance, height, 0), ChildOf{Parent: pivot})
	}

	ivory := plain(0.8, 0.74, 0.6, 0.18)

	switch index {
	case 0:
		s.spawn(sphere(radius, 48), pal.Steel, NewTransform(), child)

	case 1:
		ball := banded([]Color{ColorLinearRGB(0.85, 0.62, 0.30), ColorLinearRGB(0.75, 0.45, 0.18)}, 3)
		s.spawn(ball, plain(1, 1, 1, 0.12), NewTransform(), child)

	case 2:
		ball := globe(radius, 64)
		enamel := StandardMaterial{BaseColor: ColorWhite, Metallic: 1, PerceptualRoughness: 1}
		enamel.Texture = assets.Texture("earth.png").Await()
		enamel.RoughnessMetallicTexture = assets.TextureWithSettings("earth_arm.png", &LoadTextureSettings{
			TextureFromImageOptions: TextureFromImageOptions{Linear: true},
		}).Await()
		tilt := NewTransform().WithRotationZ(-0.41)
		s.spawn(ball, enamel, tilt, child)

		// axis and meridian ring
		meridian := torus(radius+0.012, 0.0028, 64, 6).move(NewTransform().WithRotationX(pi / 2))
		meridian.add(tube([]glm.Vec3f{glm.V3f(0, -radius-0.018, 0), glm.V3f(0, radius+0.018, 0)}, 6, constant(0.002)), NewTransform())
		s.spawn(meridian, pal.Brass, tilt, child)
		moon(0.155, 0.02, 0.01, 3, 1, ivory)

	case 3:
		s.spawn(sphere(radius, 48), plain(0.55, 0.10, 0.035, 0.16), NewTransform(), child)
		moon(0.08, 0.007, 0.0, 5, 0, pal.Steel)
		moon(0.105, 0.006, 0.01, 3.3, 2, pal.Steel)

	case 4:
		ball := banded([]Color{
			ColorLinearRGB(0.72, 0.52, 0.32), ColorLinearRGB(0.42, 0.16, 0.06), ColorLinearRGB(0.80, 0.66, 0.46),
			ColorLinearRGB(0.55, 0.28, 0.12), ColorLinearRGB(0.75, 0.6, 0.42),
		}, 4.5)
		s.spawn(ball, plain(1, 1, 1, 0.14), NewTransform(), child)
		moon(0.20, 0.013, 0.02, 6, 0, ivory)
		moon(0.235, 0.012, -0.01, 4.1, 2, pal.Copper)
		moon(0.275, 0.018, 0.0, 2.9, 4, pal.Steel)
		moon(0.32, 0.016, 0.01, 1.8, 5, ivory)

	case 5:
		ball := banded([]Color{
			ColorLinearRGB(0.78, 0.60, 0.34), ColorLinearRGB(0.66, 0.45, 0.22), ColorLinearRGB(0.82, 0.68, 0.44),
		}, 4)
		s.spawn(ball, plain(1, 1, 1, 0.16), NewTransform(), child)

		tilt := NewTransform().WithRotationZ(0.42)
		for i, ring := range [][2]float32{{0.145, 0.17}, {0.174, 0.208}, {0.213, 0.236}} {
			band := lathe(closed(v2(ring[0], -0.0015, ring[1], -0.0015, ring[1], 0.0015, ring[0], 0.0015)), 96)
			s.spawn(band, []StandardMaterial{pal.Brass, pal.Copper, pal.Steel}[i], tilt, child)
		}
		struts := tube([]glm.Vec3f{glm.V3f(-0.236, 0, 0), glm.V3f(0.236, 0, 0)}, 6, constant(0.0025))
		s.spawn(struts, pal.Brass, tilt, child)
	}
}

// spawnRings adds the two large pierced rings around the machine. They cast most
// of the moving shadows on the walls.
func spawnRings(s spawner, pal *palette) {
	for i, radius := range []float32{2.22, 2.5} {
		collar := 1.045 - 0.07*float32(i)
		sleeve := 0.075 + 0.008*float32(i)
		direction := []float32{1, -1}[i]

		pivot := s.commands.Spawn(
			NewTransform(),
			InheritVisibility,
			turning{Ratio: []float32{0.31, -0.22}[i], Phase: []float32{0.3, 1.2}[i]},
		).Id()

		yoke := lathe(rounded(v2(
			sleeve, collar-0.03, sleeve+0.02, collar-0.03, sleeve+0.02, collar+0.03, sleeve, collar+0.03,
		), 0.004, 2), 40)

		half := smooth([]glm.Vec3f{
			glm.V3f(sleeve, collar, 0),
			glm.V3f(radius*0.5, collar-0.03, 0),
			glm.V3f(radius*0.8, collar+0.02, 0),
			glm.V3f(radius*0.95, collar+0.25, 0),
			glm.V3f(radius+0.03, collar+0.75, 0),
			glm.V3f(radius+0.045, bulbHeight, 0),
		}, 10)

		for _, turn := range []glm.Rad{0, pi} {
			side := tube(half, 12, func(t float32) float32 { return lerp(0.024, 0.013, t) })
			side.add(scroll(0.09, 1.8, 0.008), TransformFromXYZ(radius*0.66, collar+0.01, 0))
			side.add(scroll(0.06, 1.8, 0.006), TransformFromXYZ(radius*0.42, collar-0.01, 0))
			pin := lathe(rounded(v2(0, -0.04, 0.012, -0.035, 0.02, -0.02, 0.02, 0.02, 0.012, 0.03, 0.012, 0.08, 0, 0.08), 0.003, 2), 20)
			side.add(pin, TransformFromXYZ(radius+0.045, bulbHeight, 0).WithRotationZ(pi/2))
			yoke.add(side, NewTransform().WithRotationY(turn))
		}
		s.spawn(yoke, pal.Brass, NewTransform(), ChildOf{Parent: pivot})

		s.spawn(
			piercedRing(radius, 0.075, 60+12*i),
			[]StandardMaterial{pal.Brass, pal.Copper}[i],
			TransformFromXYZ(0, bulbHeight, 0),
			tilting{Ratio: []float32{0.23, 0.17}[i] * direction, Phase: 0.9 + 2*float32(i), Amount: []float32{0.5, 0.4}[i]},
			ChildOf{Parent: pivot},
		)
	}
}

// piercedRing is a hoop with two rims and round openings between them
func piercedRing(radius, half float32, openings int) *shape {
	ring := &shape{}

	rim := rounded(closed(v2(
		radius-0.012, -0.011, radius+0.012, -0.011, radius+0.012, 0.011, radius-0.012, 0.011,
	)), 0.003, 2)
	for _, side := range []float32{-1, 1} {
		ring.add(lathe(rim, 200), TransformFromXYZ(0, side*half, 0))
	}

	step := 2 * pi / float32(openings)
	pitch := radius * step
	hoop := torus(min(half, pitch/2)*0.82, 0.007, 20, 6)
	bar := tube([]glm.Vec3f{glm.V3f(0, -half, 0), glm.V3f(0, half, 0)}, 6, constant(0.009))
	upright := glm.RotationXQuat(pi / 2)

	for i := range openings {
		angle := float32(i) * step
		if i%2 == 0 {
			ring.add(bar, inBay(angle, radius, 0))
			continue
		}
		tr := inBay(angle, radius, 0)
		tr.Rotation = tr.Rotation.Mul(upright)
		ring.add(hoop, tr)
	}

	return ring
}

// filament marks the glowing wire of the bulb
var _ = ValidateComponent[filament]()

type filament struct {
	Component[filament]
}

func spawnBulb(s spawner, pal *palette) {
	center := TransformFromXYZ(0, bulbHeight, 0)

	// the socket would put the whole machine in its shadow
	socket := lathe(rounded(v2(
		0, -0.33, 0.03, -0.33, 0.045, -0.3, 0.03, -0.27, 0.036, -0.25, 0.06, -0.22,
		0.062, -0.17, 0.055, -0.16, 0.06, -0.15, 0.055, -0.14, 0.06, -0.13, 0.05, -0.115, 0, -0.115,
	), 0.004, 2), 40)
	s.spawn(socket, pal.Brass, center, NotShadowCaster{})

	// a wreath of flames
	var wreath []glm.Vec2f
	const rays = 16
	for i := range rays * 12 {
		angle := 2 * pi * float32(i) / (rays * 12)
		phase := math32.Mod(float32(i)/12, 1)
		tip := math32.Pow(1-math32.Abs(2*phase-1), 1.6)
		length := []float32{0.24, 0.19}[(i/12)%2]
		sin, cos := math32.Sincos(angle + 0.09*tip*math32.Sin(tip*5))
		radius := 0.115 + (length-0.115)*tip
		wreath = append(wreath, glm.V2f(radius*cos, radius*sin))
	}
	s.spawn(extrude(wreath, [][]glm.Vec2f{ellipse(0.055, 0.055, 32)}, 0.008, 0.002), pal.Gold, TransformFromXYZ(0, bulbHeight-0.18, 0), NotShadowCaster{})

	// carbon filament in a double loop
	var wire []glm.Vec3f
	for i := range 161 {
		t := float32(i) / 160
		angle := 2 * pi * t * 5
		swell := math32.Sin(pi * t)
		wire = append(wire, glm.V3f(
			0.028*swell*math32.Cos(angle)+0.018*(2*t-1),
			-0.06+0.1*swell,
			0.028*swell*math32.Sin(angle),
		))
	}
	s.spawn(tube(wire, 6, constant(0.0025)), pal.Black, center, filament{}, NotShadowCaster{})

	profile := v2(
		0.03, -0.115, 0.045, -0.105, 0.06, -0.085, 0.09, -0.055, 0.105, -0.02,
		0.108, 0.02, 0.097, 0.058, 0.07, 0.09, 0.035, 0.108, 0.01, 0.113, 0.004, 0.125, 0, 0.128,
	)
	glass := plain(1, 0.95, 0.85, 0.05)
	glass.BaseColor = glass.BaseColor.WithAlpha(0.06)
	glass.AlphaMode = AlphaModeBlend
	s.spawn(lathe(rounded(profile, 0.02, 4), 48), glass, center, filament{})
}
