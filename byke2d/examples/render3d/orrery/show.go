package main

import (
	"github.com/chewxy/math32"
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/examples/shared"
	"github.com/oliverbestmann/byke/byke2d/glm"
	"github.com/oliverbestmann/byke/byke2d/vyn"
)

const (
	// the show repeats after this many seconds
	showLength = 72

	// full speed of the drive shaft in radians per second
	fullSpeed = 1.2
)

type show struct {
	Time float32

	noBulb, noMoon, noReflections, noBloom, noAir bool
}

// phase is the position in the current round
func (s *show) phase() float32 {
	return math32.Mod(s.Time, showLength)
}

// heat of the filament
func (s *show) heat() float32 {
	if s.noBulb {
		return 0
	}

	t := s.phase()
	return smoothstep(6, 10.5, t) * (1 - smoothstep(65, 71, t))
}

func driveSpeed(phase float32) float32 {
	slow := smoothstep(10, 15, phase) * 0.35
	fast := smoothstep(16, 28, phase) * 0.65
	return fullSpeed * (slow + fast) * (1 - smoothstep(60, 70, phase))
}

func showSystem(vt VirtualTime, keys Keys, state *show, drive *clockwork) {
	previous := state.Time
	state.Time = float32(vt.Elapsed.Seconds())
	if shared.InTesting {
		// show the dragon in the snapshot
		state.Time += 52
	}

	const step = 1.0 / 60
	for t := previous; t < state.Time; t += step {
		drive.Speed = driveSpeed(math32.Mod(t, showLength))
		drive.Angle += drive.Speed * min(step, state.Time-t)
	}

	for key, off := range map[vyn.Key]*bool{
		vyn.KeyDigit1: &state.noBulb,
		vyn.KeyDigit2: &state.noMoon,
		vyn.KeyDigit3: &state.noReflections,
		vyn.KeyDigit4: &state.noBloom,
		vyn.KeyDigit5: &state.noAir,
	} {
		if keys.IsJustPressed(key) {
			*off = !*off
		}
	}
}

var (
	_ = ValidateComponent[sunLight]()
	_ = ValidateComponent[moonLight]()
)

// sunLight marks the light of the bulb
type sunLight struct {
	Component[sunLight]
}

type moonLight struct {
	Component[moonLight]
}

var cameraBloom = func() Bloom {
	bloom := BloomNatural
	bloom.Intensity = 0.09
	return bloom
}()

// glowColor is the color of a hot filament
func glowColor(heat float32) glm.Vec3f {
	red, orange, warm := glm.V3f(1, 0.1, 0.01), glm.V3f(1, 0.42, 0.13), glm.V3f(1, 0.7, 0.4)
	if heat < 0.5 {
		return mix(red, orange, heat*2)
	}
	return mix(orange, warm, heat*2-1)
}

func lightsSystem(
	state *show,
	probe *reflectionProbe,
	sun Single[struct {
		_     With[sunLight]
		Light *PointLight
	}],
	moon Single[struct {
		_     With[moonLight]
		Light *DirectionalLight
	}],
	filaments Query[struct {
		_        With[filament]
		Material *StandardMaterial
	}],
	cameras Query[struct {
		_           Or[With[mainCamera], With[mirrorCamera]]
		Exposure    *Exposure
		Bloom       *Bloom
		Environment *EnvironmentMapLight
		Main        Has[mainCamera]
	}],
) {
	heat := state.heat()
	glow := glowColor(heat)
	power := heat * heat * heat

	sun.Value.Light.Color = ColorLinearRGB(glow.XYZ())
	sun.Value.Light.Intensity = 45_000 * power

	for item := range filaments.Items() {
		strength := 45_000 * power
		if item.Material.AlphaMode == AlphaModeBlend {
			// the glass glows a bit
			strength = 900 * power
		}
		item.Material.EmissiveScale = glow.Scale(strength)
		item.Material.EmissiveExposureWeight = 1
	}

	moon.Value.Light.Illuminance = 1500
	if state.noMoon {
		moon.Value.Light.Illuminance = 0
	}

	// the eye adapts to the darkness
	exposure := lerp(7.4, 9.3, smoothstep(0, 0.6, power))

	for item := range cameras.Items() {
		item.Exposure.EV100 = exposure

		*item.Environment = probe.light()
		if state.noReflections {
			item.Environment.Intensity = 0
		}

		if item.Main.Exists() {
			*item.Bloom = cameraBloom
			if state.noBloom {
				item.Bloom.Intensity = 0
			}
		}
	}
}
