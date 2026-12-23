package main

import (
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
	"github.com/oliverbestmann/byke/byke2d/wgsl"
	"github.com/oliverbestmann/webgpu/wgpu"
)

// The air in the room is dusty, so light becomes visible in it. A stack of
// slices at growing distances from the camera fills the view. Each slice adds the
// light that is scattered in the air around it, unless something in front hides it.
//
// This is slow, so a separate camera renders the slices into a small image, and the
// main camera adds it to the scene. The small image also needs the scene to hide the
// slices behind it. The exposure of the camera is so low that the scene is black.
const (
	airSlices = 24
	airNear   = 0.3
	airFar    = 15.0
)

var (
	_ = ValidateComponent[airCamera]()
	_ = ValidateComponent[airImage]()
)

type airCamera struct {
	Component[airCamera]
}

type airImage struct {
	Component[airImage]
}

func PluginAir(app *App) {
	app.AddPlugin(PluginMaterial[airMaterial, *airMaterial])
	app.AddSystems(Startup, setupAirSystem)
	app.AddSystems(PostUpdate, airSystem)
}

func setupAirSystem(commands *Commands, ctx *RenderContext) {
	// the vertex shader moves the slices in front of the camera. the size here only
	// has to be large enough so that the mesh is always in view
	const size = 1000

	stack := func(count int) *Mesh {
		slices := &shape{}
		for i := range count {
			corner := func(x, y float32) uint32 {
				return slices.vertex(glm.V3f(x*size, y*size, float32(i-count/2)), glm.V3f(0, 0, 1), glm.V2f(float32(i), 0))
			}
			slices.quad(corner(-1, -1), corner(1, -1), corner(1, 1), corner(-1, 1))
		}
		return slices.texturedMesh()
	}

	texture := newImage(ctx, 16, 16)

	commands.Spawn(
		airCamera{},
		Camera3d,
		Camera{Order: -1},
		HDR{},
		TonemappingNone,
		DebandDitherOff,
		Bloom{},
		Exposure{EV100: 60},
		ClearColor{Color: ColorBlack},
		PerspectiveProjection{Near: 0.05, Far: 100},
		RenderTarget{Texture: texture},
		RenderLayersOf(layerRoom, layerMachine, layerFloor, layerAir),
	)

	commands.Spawn(
		MeshInstance{Mesh: stack(airSlices)},
		airMaterial{},
		RenderLayersOf(layerAir),
		NotShadowCaster{},
	)

	commands.Spawn(
		airImage{},
		MeshInstance{Mesh: stack(1)},
		imageMaterial{Strength: 1, imageBindGroup: imageBindGroup{Texture: texture.Texture, Source: "haze"}},
		RenderLayersOf(layerHaze),
		NotShadowCaster{},
	)
}

func airSystem(
	ctx *RenderContext,
	screen ScreenSize,
	state *show,
	view Single[struct {
		_          With[mainCamera]
		Transform  Transform
		Projection PerspectiveProjection
		Exposure   Exposure
	}],
	camera Single[struct {
		_          With[airCamera]
		Camera     *Camera
		Transform  *Transform
		Projection *PerspectiveProjection
		Target     *RenderTarget
	}],
	image Single[struct {
		_        With[airImage]
		Material *imageMaterial
	}],
	air Single[struct{ Material *airMaterial }],
) {
	resizeImage(ctx, screen, 3, camera.Value.Target, image.Value.Material)
	*camera.Value.Transform = view.Value.Transform
	*camera.Value.Projection = view.Value.Projection

	camera.Value.Camera.Inactive = state.noAir
	image.Value.Material.Strength = 1
	if state.noAir {
		image.Value.Material.Strength = 0
	}

	air.Value.Material.Density = 0.01 * view.Value.Exposure.Exposure()
}

type airMaterial struct {
	ComparableComponent[airMaterial]

	// Density of the dust, multiplied by the exposure of the main camera
	Density float32

	resolved *MaterialBindGroupHandle
}

func (m *airMaterial) ResolveBindGroup(cache *MaterialBindGroupHandleCache) {
	cache.ResolveBindGroup(&m.resolved, airBindGroup{})
}

func (m airMaterial) BindGroup() *MaterialBindGroupHandle {
	return m.resolved
}

func (m airMaterial) WriteUniforms(w *wgsl.StructWriter) {
	w.AppendFloat32(m.Density)
	w.AppendFloat32(airNear)
	w.AppendFloat32((airFar - airNear) / airSlices)
}

type airBindGroup struct{}

func (m *airBindGroup) Shader() *ShaderDef {
	values := ShaderValues{}
	values.Set("LIGHTING", true)

	return &ShaderDef{
		Label:         "air material",
		Source:        shaderSource("air"),
		VertexEntry:   "vs_main",
		FragmentEntry: "fs_main",
		Values:        values,
	}
}

func (m *airBindGroup) values() MaterialValues {
	return MaterialValues{AlphaMode: AlphaModeAdd, DoubleSided: true}
}

func (m *airBindGroup) IsOrderIndependent() bool {
	return true
}

func (m *airBindGroup) Specialize(pipeline *RenderPipelineDescriptor) {
	m.values().Specialize(pipeline)

	pipeline.Layout = append(pipeline.Layout, SequentialLayout(
		BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false),
	))
}

func (m *airBindGroup) Bindings() []wgpu.BindGroupEntry {
	return nil
}

func (m *airBindGroup) PipelineKey() MaterialPipelineKey {
	hash := HashFor[airBindGroup]()
	hash.Int(m.values().PipelineKey())
	return MaterialPipelineKey(hash)
}
