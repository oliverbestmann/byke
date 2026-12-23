package main

import (
	"math/rand/v2"

	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
)

// moonDirection points through the slit in the dome
var moonDirection = glm.V3f(0.03, 0.6, -0.8).Normalize()

func spawnSky(commands *Commands, assets *Assets) {
	s := spawner{commands: commands, layer: layerRoom}
	up := glm.V3f(0, 1, 0)

	commands.Spawn(
		moonLight{},
		DirectionalLight{
			Color:            ColorLinearRGB(0.52, 0.7, 1),
			ShadowsEnabled:   true,
			ShadowVolumes:    []glm.Vec3f{glm.V3f(7, 7, 60), glm.V3f(20, 20, 60)},
			ShadowDepthBias:  DefaultDirectionalLight.ShadowDepthBias,
			ShadowNormalBias: DefaultDirectionalLight.ShadowNormalBias,
		},
		translation(moonDirection.Scale(25).Add(glm.V3f(0, bulbHeight, 0))).
			LookingTo(moonDirection.Scale(-1), up),
	)

	// the sky outside of the opening also gives a bit of light
	commands.Spawn(
		PointLight{Color: ColorLinearRGB(0.35, 0.55, 1), Intensity: 36_000, Range: 60},
		translation(moonDirection.Scale(30)),
	)

	surface := plain(0, 0, 0, 1)
	surface.EmissiveTexture = assets.Texture("moon.jpg").Await()
	surface.EmissiveScale = glm.V3f(75, 80, 88)
	surface.EmissiveExposureWeight = 1
	s.spawnMesh(
		globe(2, 48).texturedMesh(), surface,
		translation(moonDirection.Scale(60)).LookingTo(moonDirection, up),
		NotShadowCaster{},
	)

	rng := rand.New(rand.NewPCG(3, 9))
	for i, brightness := range []float32{60, 200, 700} {
		stars := &shape{}
		for range []int{500, 160, 30}[i] {
			angle := 2 * pi * rng.Float32()
			y := rng.Float32()
			position := polar(70*math32.Sqrt(1-y*y), angle, 70*y)
			stars.add(sphere(lerp(0.06, 0.1, rng.Float32()), 4), translation(position))
		}

		glow := plain(0, 0, 0, 1)
		glow.EmissiveScale = glm.V3f(0.8, 0.9, 1).Scale(brightness)
		glow.EmissiveExposureWeight = 1
		s.spawn(stars, glow, NewTransform(), NotShadowCaster{})
	}
}
