package main

import (
	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/glm"
	"github.com/oliverbestmann/byke/byke2d/wgsl"
	"github.com/oliverbestmann/webgpu/wgpu"
)

// The floor is polished: a second camera renders the room as seen from below the
// floor, and a transparent plane right above the floor adds that image.

var (
	_ = ValidateComponent[mainCamera]()
	_ = ValidateComponent[mirrorCamera]()
	_ = ValidateComponent[mirrorFloor]()
)

type mainCamera struct {
	Component[mainCamera]
}

type mirrorCamera struct {
	Component[mirrorCamera]
}

type mirrorFloor struct {
	Component[mirrorFloor]
}

func PluginMirror(app *App) {
	app.AddPlugin(PluginMaterial[imageMaterial, *imageMaterial])
	app.AddSystems(Startup, setupMirrorSystem)
	app.AddSystems(PostUpdate, mirrorSystem)
}

func newImage(ctx *RenderContext, width, height uint32) *RenderTexture {
	return AsRenderTexture(NewTextureFromDesc(ctx, NewTextureDescriptor{
		TextureDescriptor: &wgpu.TextureDescriptor{
			Label:         "Image",
			Format:        hdrFormat,
			Usage:         wgpu.TextureUsageRenderAttachment | wgpu.TextureUsageTextureBinding,
			Dimension:     wgpu.TextureDimension2D,
			Size:          wgpu.Extent3D{Width: width, Height: height, DepthOrArrayLayers: 1},
			MipLevelCount: 3,
			SampleCount:   1,
		},
	}))
}

// resizeImage keeps an image at a fraction of the size of the screen
func resizeImage(ctx *RenderContext, screen ScreenSize, divisor uint32, target *RenderTarget, material *imageMaterial) {
	width, height := max(1, uint32(screen.X)/divisor), max(1, uint32(screen.Y)/divisor)

	if size := target.Texture.Descriptor.Size; size.Width != width || size.Height != height {
		texture := newImage(ctx, width, height)
		target.Texture = texture
		material.Texture = texture.Texture
	}
}

func setupMirrorSystem(commands *Commands, ctx *RenderContext, probe *reflectionProbe) {
	texture := newImage(ctx, 16, 16)

	commands.Spawn(
		mirrorCamera{},
		Camera3d,
		Camera{Order: -1},
		HDR{},
		TonemappingNone,
		DebandDitherOff,
		Bloom{},
		Exposure{},
		ClearColor{Color: nightColor},
		PerspectiveProjection{Near: 0.05, Far: 100},
		RenderTarget{Texture: texture},
		RenderLayersOf(layerRoom, layerMachine),
		probe.light(),
	)

	commands.Spawn(
		mirrorFloor{},
		MeshInstance{Mesh: plate(ellipse(7.45, 7.45, 96), ellipse(1.28, 1.28, 96)).mesh()},
		imageMaterial{Strength: 1, imageBindGroup: imageBindGroup{Texture: texture.Texture, Source: "mirror"}},
		TransformFromXYZ(0, 0.004, 0),
		RenderLayersOf(layerFloor),
		NotShadowCaster{},
	)
}

func mirrorSystem(
	ctx *RenderContext,
	screen ScreenSize,
	view Single[struct {
		_          With[mainCamera]
		Transform  Transform
		Projection PerspectiveProjection
	}],
	mirror Single[struct {
		_          With[mirrorCamera]
		Transform  *Transform
		Projection *PerspectiveProjection
		Target     *RenderTarget
	}],
	floor Single[struct {
		_        With[mirrorFloor]
		Material *imageMaterial
	}],
) {
	// half the resolution is enough for a blurry image
	resizeImage(ctx, screen, 2, mirror.Value.Target, floor.Value.Material)

	mirror.Value.Projection.Fov = view.Value.Projection.Fov

	flip := glm.V3f(1, -1, 1)
	tr := view.Value.Transform
	position := tr.Translation.Mul(flip)
	forward := tr.Rotation.Transform(glm.V3f(0, 0, -1)).Mul(flip)
	*mirror.Value.Transform = TransformFromXYZ(position.XYZ()).LookingTo(forward, glm.V3f(0, 1, 0))
}

// imageMaterial adds an image that a camera has rendered on top of the scene
type imageMaterial struct {
	ComparableComponent[imageMaterial]
	imageBindGroup

	Strength float32

	resolved *MaterialBindGroupHandle
}

type imageBindGroup struct {
	Texture *Texture
	// name of the shader that samples the image
	Source string
}

func (m *imageMaterial) ResolveBindGroup(cache *MaterialBindGroupHandleCache) {
	cache.ResolveBindGroup(&m.resolved, m.imageBindGroup)
}

func (m imageMaterial) BindGroup() *MaterialBindGroupHandle {
	return m.resolved
}

func (m imageMaterial) WriteUniforms(w *wgsl.StructWriter) {
	w.AppendFloat32(m.Strength)
}

func (m *imageBindGroup) Shader() *ShaderDef {
	values := ShaderValues{}
	values.Set("LIGHTING", false)

	return &ShaderDef{
		Label:         m.Source + " material",
		Source:        shaderSource(m.Source),
		VertexEntry:   "vs_main",
		FragmentEntry: "fs_main",
		Values:        values,
	}
}

func (m *imageBindGroup) values() MaterialValues {
	return MaterialValues{AlphaMode: AlphaModeAdd}
}

func (m *imageBindGroup) IsOrderIndependent() bool {
	return false
}

func (m *imageBindGroup) Specialize(pipeline *RenderPipelineDescriptor) {
	m.values().Specialize(pipeline)

	pipeline.Layout = append(pipeline.Layout, SequentialLayout(
		BindingLayoutBuffer(wgpu.BufferBindingTypeReadOnlyStorage, false),
		BindingLayoutTexture2D(wgpu.TextureSampleTypeFloat, false),
		BindingLayoutSampler(wgpu.SamplerBindingTypeFiltering),
	))
}

func (m *imageBindGroup) Bindings() []wgpu.BindGroupEntry {
	return []wgpu.BindGroupEntry{
		Indexed(1, BindingTextureView(m.Texture.TextureView)),
		Indexed(2, BindingSampler(m.Texture.Sampler)),
	}
}

func (m *imageBindGroup) PipelineKey() MaterialPipelineKey {
	hash := HashFor[imageBindGroup]()
	hash.Bool(m.Source == "mirror")
	hash.Int(m.values().PipelineKey())
	return MaterialPipelineKey(hash)
}
