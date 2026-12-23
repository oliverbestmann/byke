package main

import (
	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
)

func spawnProps(commands *Commands, pal *palette, assets *Assets) {
	s := spawner{commands: commands, layer: layerRoom}

	place := func(name string, tr Transform) {
		scene := assets.GLTF(name + "/" + name + ".gltf").Await()
		commands.Spawn(SceneRoot{Handle: scene}, tr)
	}

	bay := func(bay, radius, y float32) Transform {
		return inBay(bay*bayAngle, radius, y)
	}

	place("ClassicConsole_01", bay(0, 6.75, 0))
	place("marble_bust_01", bay(0, 6.75, 0.95))
	spawnCandle(s, pal, within(bay(0, 6.7, 0.95), TransformFromXYZ(0.5, 0, 0)), 0.2)
	spawnCandle(s, pal, within(bay(0, 6.7, 0.95), TransformFromXYZ(-0.56, 0, 0)), 0.14)
	spawnCandleLight(s, polar(6.3, 0, 1.4), 900)

	place("vintage_grandfather_clock_01", bay(6, 6.95, 0))
	spawnCandelabra(s, pal, bay(6.28, 6.3, 0))

	place("ArmChair_01", bay(8.05, 6.1, 0).RotateY(0.25))
	spawnCandelabra(s, pal, bay(7.72, 6, 0))
	place("GreenChair_01", bay(9.95, 6.1, 0).RotateY(-0.25))
	spawnCandelabra(s, pal, bay(10.28, 6, 0))

	spawnTelescope(s, pal, polar(5.3, (slitBay-0.45)*bayAngle, 0))
}

// spawnCandelabra builds a floor stand with five candles
func spawnCandelabra(s spawner, pal *palette, tr Transform) {
	const height = 1.42

	stand := lathe(rounded(v2(
		0, 0.1, 0.05, 0.1, 0.06, 0.14, 0.035, 0.17, 0.022, 0.21, 0.014, 0.3, 0.016, 0.62, 0.036, 0.65,
		0.036, 0.68, 0.016, 0.71, 0.013, 0.8, 0.013, 1.06, 0.03, 1.09, 0.042, 1.13, 0.03, 1.17, 0.012, 1.2, 0.012, height, 0, height,
	), 0.012, 3), 24)

	for i := range 3 {
		leg := smooth([]glm.Vec3f{
			glm.V3f(0.03, 0.15, 0), glm.V3f(0.1, 0.17, 0), glm.V3f(0.17, 0.1, 0), glm.V3f(0.22, 0.025, 0), glm.V3f(0.27, 0.02, 0), glm.V3f(0.28, 0.05, 0),
		}, 6)
		stand.add(tube(leg, 10, func(t float32) float32 { return lerp(0.017, 0.009, t) }), NewTransform().WithRotationY(glm.Rad(float32(i)*2*pi/3)))
	}

	place := func(position glm.Vec3f, length float32) {
		pan := lathe(rounded(v2(0, -0.02, 0.012, -0.02, 0.014, -0.008, 0.045, 0.002, 0.05, 0.012, 0.045, 0.012, 0.022, 0.004, 0.02, 0.022, 0, 0.022), 0.003, 2), 24)
		stand.add(pan, translation(position))
		spawnCandle(s, pal, within(tr, translation(position)), length)
	}

	place(glm.V3f(0, height+0.02, 0), 0.2)
	for i := range 4 {
		turn := NewTransform().WithRotationY(glm.Rad((float32(i) + 0.5) * pi / 2))
		arm := smooth([]glm.Vec3f{
			glm.V3f(0.02, 1.13, 0), glm.V3f(0.08, 1.07, 0), glm.V3f(0.17, 1.1, 0), glm.V3f(0.22, 1.2, 0), glm.V3f(0.22, 1.3, 0),
		}, 8)
		stand.add(tube(arm, 10, constant(0.0075)), turn)
		place(turn.Rotation.Transform(glm.V3f(0.22, 1.31, 0)), []float32{0.17, 0.13, 0.19, 0.15}[i])
	}

	s.spawn(stand, pal.Brass, tr)
	spawnCandleLight(s, tr.Translation.Add(glm.V3f(0, height+0.245, 0)), 2600)
}

var (
	_ = ValidateComponent[flame]()
	_ = ValidateComponent[candleLight]()
)

// flame flickers by blending the morph targets of its mesh
type flame struct {
	Component[flame]
	Phase float32
}

type candleLight struct {
	Component[candleLight]
	Phase, Intensity float32
}

func spawnCandle(s spawner, pal *palette, tr Transform, length float32) {
	wax := plain(0.86, 0.74, 0.52, 0.45)
	// light from the flame shines through the wax
	wax.EmissiveScale = glm.V3f(1, 0.36, 0.08).Scale(25)
	wax.EmissiveExposureWeight = 1

	s.spawn(lathe(rounded(v2(0.0125, 0, 0.0115, length-0.003, 0.0085, length+0.001, 0.007, length-0.004, 0, length-0.005), 0.001, 2), 16), wax, tr, NotShadowCaster{})
	s.spawn(lathe(v2(0.0012, 0, 0.0012, 0.013, 0, 0.014), 6), pal.Black, within(tr, TransformFromXYZ(0, length-0.005, 0)), NotShadowCaster{})

	phase := tr.Translation.X*7 + tr.Translation.Z*13
	tip := within(tr, TransformFromXYZ(0, length+0.003, 0))

	halo := plain(0, 0, 0, 1)
	halo.EmissiveScale = glm.V3f(1, 0.4, 0.09).Scale(700)
	halo.EmissiveExposureWeight = 1
	halo.AlphaMode = AlphaModeAdd
	s.spawnMesh(flameMesh(1), halo, tip, flame{Phase: phase}, MorphWeights{Weights: make([]float32, 3)}, NotShadowCaster{})

	core := plain(0, 0, 0, 1)
	core.EmissiveScale = glm.V3f(1, 0.6, 0.22).Scale(2600)
	core.EmissiveExposureWeight = 1
	s.spawnMesh(flameMesh(0.62), core, tip, flame{Phase: phase}, MorphWeights{Weights: make([]float32, 3)}, NotShadowCaster{})
}

// flameMesh has three morph targets: leaning to both sides, and stretching
func flameMesh(size float32) *Mesh {
	const height = 0.042

	var profile []glm.Vec2f
	for i := range 15 {
		t := float32(i) / 14
		radius := 0.0088 * math32.Pow(math32.Sin(pi*math32.Pow(t, 0.62)), 0.9) * (1 - 0.35*t)
		profile = append(profile, glm.V2f(radius*size, t*height*size))
	}

	mesh := lathe(profile, 14).mesh()

	var leanX, leanZ, stretch []MorphAttributes
	for _, position := range mesh.Vertices() {
		bend := position.Y * position.Y / height
		leanX = append(leanX, MorphAttributes{Position: glm.V3f(bend, 0, 0)})
		leanZ = append(leanZ, MorphAttributes{Position: glm.V3f(0, 0, bend)})
		stretch = append(stretch, MorphAttributes{Position: glm.V3f(-0.2*position.X, position.Y, -0.2*position.Z)})
	}

	return mesh.WithMorphTarget(leanX).WithMorphTarget(leanZ).WithMorphTarget(stretch)
}

func spawnCandleLight(s spawner, position glm.Vec3f, intensity float32) {
	s.commands.Spawn(
		candleLight{Phase: position.X, Intensity: intensity},
		PointLight{Color: ColorLinearRGB(1, 0.5, 0.17), Range: 12},
		translation(position),
	)
}

// flicker is a wobbly value between -1 and 1
func flicker(time, phase float32) float32 {
	return (math32.Sin(time*7.3+phase) + math32.Sin(time*11.9+phase*2.3) + math32.Sin(time*3.1+phase*0.7)) / 3
}

func flickerSystem(
	state *show,
	flames Query[struct {
		Flame   flame
		Weights *MorphWeights
	}],
	lights Query[struct {
		Candle candleLight
		Light  *PointLight
	}],
) {
	for item := range flames.Items() {
		phase := item.Flame.Phase
		item.Weights.Weights[0] = 0.35 * flicker(state.Time*0.7, phase)
		item.Weights.Weights[1] = 0.35 * flicker(state.Time*0.6, phase+4)
		item.Weights.Weights[2] = 0.25 * flicker(state.Time, phase+9)
	}

	for item := range lights.Items() {
		item.Light.Intensity = item.Candle.Intensity * (1 + 0.12*flicker(state.Time, item.Candle.Phase))
	}
}

// spawnTelescope puts a brass telescope on a tripod that points at the moon
func spawnTelescope(s spawner, pal *palette, position glm.Vec3f) {
	const pivot = 1.25

	stand := translation(position)
	// the axis of a lathe is y
	head := within(
		translation(position.Add(glm.V3f(0, pivot, 0))).LookingTo(moonDirection, glm.V3f(0, 1, 0)),
		NewTransform().WithRotationX(-pi/2),
	)

	wood, brass := &shape{}, &shape{}
	for i := range 3 {
		angle := glm.Rad((float32(i)+0.25)*2*pi/3 + 0.3)
		leg := tube([]glm.Vec3f{glm.V3f(0.06, pivot-0.14, 0), glm.V3f(0.5, 0.03, 0)}, 4, func(t float32) float32 { return lerp(0.034, 0.022, t) })
		wood.add(leg, NewTransform().WithRotationY(angle))
		brass.add(tube([]glm.Vec3f{glm.V3f(0.49, 0.055, 0), glm.V3f(0.512, 0, 0)}, 10, constant(0.03)), NewTransform().WithRotationY(angle))
		brass.add(tube([]glm.Vec3f{glm.V3f(0.03, 0.62, 0), glm.V3f(0.28, 0.6, 0)}, 8, constant(0.007)), NewTransform().WithRotationY(angle))
	}
	brass.add(lathe(rounded(v2(0, 0.59, 0.045, 0.59, 0.045, 0.65, 0, 0.65), 0.008, 3), 24), NewTransform())
	brass.add(lathe(rounded(v2(0, pivot-0.2, 0.05, pivot-0.2, 0.1, pivot-0.16, 0.1, pivot-0.12, 0.035, pivot-0.1, 0.03, pivot-0.05, 0, pivot-0.05), 0.008, 3), 32), NewTransform())

	leather := lathe(rounded(v2(0, -0.62, 0.066, -0.62, 0.074, 0.4, 0, 0.4), 0.002, 2), 40)

	metal := lathe(rounded(v2(
		0, -0.95, 0.024, -0.95, 0.028, -0.93, 0.02, -0.91, 0.02, -0.84, 0.036, -0.83, 0.036, -0.8, 0.03, -0.79, 0.03, -0.68, 0.072, -0.64, 0.072, -0.6, 0.06, -0.59,
	), 0.004, 3), 40)
	metal.add(lathe(rounded(v2(0.07, 0.39, 0.08, 0.39, 0.08, 0.43, 0.075, 0.44, 0.075, 0.72, 0.09, 0.74, 0.092, 0.98, 0.098, 0.985, 0.098, 1.01, 0.082, 1.01, 0.08, 0.86, 0, 0.86), 0.004, 3), 40), NewTransform())
	for _, y := range []float32{-0.08, 0.08} {
		metal.add(lathe(rounded(v2(0.066, y-0.02, 0.082, y-0.02, 0.082, y+0.02, 0.066, y+0.02), 0.004, 2), 40), NewTransform())
	}
	// finder scope and the bracket below
	metal.add(lathe(rounded(v2(0, -0.5, 0.012, -0.5, 0.012, -0.42, 0.018, -0.41, 0.018, -0.1, 0.024, -0.09, 0.024, 0, 0, 0), 0.003, 2), 20), TransformFromXYZ(0, 0, -0.115))
	metal.add(box(0.05, 0.1, 0.08, 0.01), TransformFromXYZ(0, 0, 0.09))

	s.spawn(wood, pal.Wood, stand)
	s.spawn(brass, pal.Brass, stand)
	s.spawn(metal, pal.Brass, head)
	s.spawn(leather, plain(0.05, 0.012, 0.01, 0.5), head)
}
