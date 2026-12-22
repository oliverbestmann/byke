package main

import (
	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/examples/shared"
	"github.com/oliverbestmann/byke/byke2d/glm"
)

// An earth-like planet with an atmosphere, volumetric clouds, sun glint on the
// water, city lights at night and a nebula in the background.
//
// There are no image assets. Go code in planet.go bakes noise into cube maps on
// the gpu during the first frames, then one fullscreen shader (assets/planet.wgsl)
// ray traces the scene. Bloom and tonemapping are the built-in ones.

func main() {
	var app App

	app.AddPlugin(PluginRender)
	app.AddPlugin(PluginPlanet)

	app.AddSystems(Startup, setupSystem)
	app.AddSystems(Update, orbitCameraSystem, ExitOnEscapeSystem)

	shared.RunAppInTest(app, shared.FramesToSnapshot{10})
}

func setupSystem(commands *Commands) {
	bloom := BloomNatural
	bloom.Intensity = 0.05

	commands.Spawn(
		Camera3d,
		Camera{},
		HDR{},
		TonemappingAcesFitted,
		bloom,
		ClearColor{Color: ColorBlack},
		PerspectiveProjection{Fov: glm.DegToRad(34), Near: 0.1, Far: 100},
	)
}

// orbitCameraSystem moves the camera slowly around the planet. The planet has
// radius 1 and sits at the origin, the sun does not move. The orbit starts on the
// night side, right before the sun rises behind the planet.
func orbitCameraSystem(
	vt VirtualTime,
	screen ScreenSize,
	textures *planetTextures,
	elapsed *Local[float32],
	camera Single[struct {
		_         With[Camera]
		Transform *Transform
	}],
) {
	const secondsPerOrbit = 150
	const startAngle = 4.265

	if textures.Ready {
		elapsed.Value += vt.DeltaSecs
	}

	time := elapsed.Value
	if shared.InTesting {
		// show the day side in the snapshot
		time += 33
	}

	angle := time*2*math32.Pi/secondsPerOrbit + startAngle
	latitude := 0.1 + 0.28*math32.Sin(time*0.05)

	// alternate between close passes and views of the full planet
	near := 0.5 + 0.5*math32.Cos(time*0.07)
	distance := 3.9 - 1.4*near

	// keep the planet in view on portrait screens
	if aspect := screen.X / screen.Y; aspect < 1.2 {
		distance *= 1.2 / aspect
	}

	sinAngle, cosAngle := math32.Sincos(angle)
	sinLat, cosLat := math32.Sincos(latitude)
	position := glm.V3f(cosLat*sinAngle, sinLat, cosLat*cosAngle).Scale(distance)

	// look at the upper right edge of the planet when close
	right := glm.V3f(cosAngle, 0, -sinAngle)
	target := right.Scale(0.35).Add(glm.V3f(0, 0.25, 0)).Scale(near)

	*camera.Value.Transform = TransformFromXYZ(position.XYZ()).LookingAt(target, glm.V3f(0, 1, 0))
}
