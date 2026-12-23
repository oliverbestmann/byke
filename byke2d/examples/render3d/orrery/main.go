// The Orrery: a mechanical solar system in a dark observatory. A light bulb is
// the sun. When it warms up, the gears start to turn, and the clockwork dragon
// that sleeps around the machine takes off.
package main

import (
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/examples/shared"
)

func main() {
	var app App

	app.AddPlugin(PluginRender)
	app.AddPlugin(PluginProbe)
	app.AddPlugin(PluginMirror)
	app.AddPlugin(PluginAir)
	app.AddPlugin(shared.PluginHint("Drag to look around\n1 bulb  2 moon  3 reflections  4 bloom  5 dust"))
	app.InsertResource(ShadowMapConfig{Size: 1024})
	app.InsertResource(GlobalAmbientLightNone)
	app.InsertResource(clockwork{})
	app.InsertResource(show{})
	app.InsertResource(dragon{})

	app.AddSystems(Startup, setupSystem)
	app.AddSystems(Update, ExitOnEscapeSystem)
	app.AddSystems(Update, System(
		showSystem, turnMachineSystem, lightsSystem, flickerSystem, dragonSystem, cameraSystem,
	).Chain())

	// no snapshot: a few bright pixels in the mirror image of the floor differ between runs
	shared.RunAppInTest(app, shared.FramesToSnapshot{})
}

func setupSystem(commands *Commands, assets *Assets, probe *reflectionProbe) {
	pal := loadPalette(assets)
	spawnRoom(commands, &pal)
	spawnMachine(commands, &pal, assets)
	spawnProps(commands, &pal, assets)
	spawnDragon(commands)
	spawnSky(commands, assets)

	commands.Spawn(
		sunLight{},
		PointLight{Range: 30, ShadowsEnabled: true, ShadowDepthBias: DefaultPointLight.ShadowDepthBias, ShadowNormalBias: DefaultPointLight.ShadowNormalBias},
		TransformFromXYZ(0, bulbHeight, 0),
	)

	commands.Spawn(
		mainCamera{}, probe.light(),
		Camera3d, Camera{}, HDR{}, MSAA{},
		cameraBloom,
		TonemappingAcesFitted,
		Exposure{},
		ClearColor{Color: nightColor},
		RenderLayersOf(layerRoom, layerMachine, layerFloor, layerHaze),
		PerspectiveProjection{Near: 0.05, Far: 100},
	)
}

var nightColor = ColorLinearRGB(0.0012, 0.002, 0.005)
