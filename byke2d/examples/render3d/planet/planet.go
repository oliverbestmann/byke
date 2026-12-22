package main

import (
	"embed"
	"fmt"
	"io/fs"
	"math/bits"

	. "github.com/oliverbestmann/byke"
	. "github.com/oliverbestmann/byke/byke2d"
	"github.com/oliverbestmann/byke/byke2d/examples/shared"
	"github.com/oliverbestmann/webgpu/wgpu"
)

//go:embed assets/*.wgsl
var shaderFS embed.FS

// fadeInSeconds is how long the picture takes to fade in once everything is baked
const fadeInSeconds = 2.5

func PluginPlanet(app *App) {
	app.InsertResource(planetTextures{})

	// the shaders import each other as package::planet::<name>
	shaders, _ := app.World().ResourceOf[Shaders]()
	for _, name := range []string{"noise", "atmosphere"} {
		shaders.Add("planet/"+name+".wgsl", shaderSource(name))
	}

	app.AddSystems(Render, System(bakePlanetSystem).InSet(RenderPhasePrepareResources))
	app.AddSystems(Core3d, System(drawPlanetSystem).InSet(Core3dSky))
	app.AddSystems(Update, fadeInSystem)
}

func shaderSource(name string) string {
	source, err := fs.ReadFile(shaderFS, "assets/"+name+".wgsl")
	if err != nil {
		panic(err)
	}

	return string(source)
}

type planetTextures struct {
	Transmittance *Texture
	MultiScatter  *Texture
	Height        *Texture
	Color         *Texture
	Light         *Texture
	Clouds        *Texture
	Nebula        *Texture

	// passes still to run
	pending []bakePass

	Ready bool
}

// bakePass renders one layer of the targets with a fullscreen triangle.
type bakePass struct {
	Shader  string
	Entry   string
	Targets []*Texture
	Layer   uint32

	// optional input of the shader, the result of an earlier pass
	Input *Texture
}

func (t *planetTextures) init(ctx *RenderContext) {
	// textures are smaller in the tests, those run on a software renderer
	size := uint32(2048)
	if shared.InTesting {
		size = 512
	}

	t.Transmittance = newBakeTexture(ctx, "Transmittance", wgpu.TextureFormatRGBA16Float, 256, 64, 1)
	t.MultiScatter = newBakeTexture(ctx, "MultiScatter", wgpu.TextureFormatRGBA16Float, 32, 32, 1)
	t.Height = newBakeTexture(ctx, "Height", wgpu.TextureFormatR16Float, size, size, 6)
	t.Color = newBakeTexture(ctx, "Color", wgpu.TextureFormatRGBA8UnormSrgb, size, size, 6)
	t.Light = newBakeTexture(ctx, "Light", wgpu.TextureFormatRGBA8Unorm, size, size, 6)
	t.Clouds = newBakeTexture(ctx, "Clouds", wgpu.TextureFormatRG8Unorm, size, size, 6)
	t.Nebula = newBakeTexture(ctx, "Nebula", wgpu.TextureFormatRGBA16Float, size/2, size/2, 6)

	bake := func(shader, entry string, input *Texture, targets ...*Texture) {
		for layer := range targets[0].Descriptor.Size.DepthOrArrayLayers {
			t.pending = append(t.pending, bakePass{
				Shader:  shader,
				Entry:   entry,
				Targets: targets,
				Layer:   layer,
				Input:   input,
			})
		}
	}

	bake("bake-atmosphere", "transmittance", nil, t.Transmittance)
	bake("bake-atmosphere", "multi_scatter", t.Transmittance, t.MultiScatter)
	bake("bake-surface", "height", nil, t.Height)
	bake("bake-surface", "surface", t.Height, t.Color, t.Light)
	bake("bake-clouds", "clouds", nil, t.Clouds)
	bake("bake-nebula", "nebula", nil, t.Nebula)
}

func newBakeTexture(ctx *RenderContext, label string, format wgpu.TextureFormat, width, height, layers uint32) *Texture {
	mipLevels := uint32(1)
	viewDimension := wgpu.TextureViewDimension2D

	if layers == 6 {
		mipLevels = uint32(bits.Len32(width))
		viewDimension = wgpu.TextureViewDimensionCube
	}

	return NewTextureFromDesc(ctx, NewTextureDescriptor{
		TextureDescriptor: &wgpu.TextureDescriptor{
			Label:         label,
			Format:        format,
			Usage:         wgpu.TextureUsageRenderAttachment | wgpu.TextureUsageTextureBinding,
			Dimension:     wgpu.TextureDimension2D,
			Size:          wgpu.Extent3D{Width: width, Height: height, DepthOrArrayLayers: layers},
			MipLevelCount: mipLevels,
			SampleCount:   1,
		},
		TextureViewDescriptor: &wgpu.TextureViewDescriptor{
			Label:           label,
			Format:          format,
			Dimension:       viewDimension,
			MipLevelCount:   mipLevels,
			ArrayLayerCount: layers,
			Aspect:          wgpu.TextureAspectAll,
		},
	})
}

// bakePlanetSystem runs one bake pass per frame, so slow gpus stay responsive.
func bakePlanetSystem(ctx *RenderContext, pipelines *PipelineCache, textures *planetTextures) {
	if textures.Ready {
		return
	}

	if textures.Transmittance == nil {
		textures.init(ctx)
	}

	for len(textures.pending) > 0 {
		pass := textures.pending[0]
		textures.pending = textures.pending[1:]

		pass.run(ctx, pipelines)

		if pass.Layer == pass.Targets[0].Descriptor.Size.DepthOrArrayLayers-1 {
			for _, target := range pass.Targets {
				ctx.MipmapGenerator.Generate(target)
			}
		}

		if !shared.InTesting {
			break
		}
	}

	if len(textures.pending) == 0 {
		// only needed to bake the surface
		textures.Height.Release()
		textures.Ready = true
	}
}

func (b bakePass) run(ctx *RenderContext, pipelines *PipelineCache) {
	config := bakePipeline{Shader: b.Shader, Entry: b.Entry}

	var attachments []wgpu.RenderPassColorAttachment
	for idx, target := range b.Targets {
		view := target.Texture.CreateView(&wgpu.TextureViewDescriptor{
			Label:           "Bake",
			Format:          target.Descriptor.Format,
			Dimension:       wgpu.TextureViewDimension2D,
			MipLevelCount:   1,
			BaseArrayLayer:  b.Layer,
			ArrayLayerCount: 1,
			Aspect:          wgpu.TextureAspectAll,
		})
		defer view.Release()

		config.Formats[idx] = target.Descriptor.Format

		attachments = append(attachments, wgpu.RenderPassColorAttachment{
			View:    view,
			LoadOp:  wgpu.LoadOpClear,
			StoreOp: wgpu.StoreOpStore,
		})
	}

	if b.Input != nil {
		config.InputDimension = wgpu.TextureViewDimension2D
		if b.Input.Descriptor.Size.DepthOrArrayLayers == 6 {
			config.InputDimension = wgpu.TextureViewDimensionCube
		}
	}

	pipeline := pipelines.Specialize(config)

	enc := ctx.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "Bake"})
	defer enc.Release()

	pass := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		Label:            "Bake " + b.Entry,
		ColorAttachments: attachments,
	})

	pass.SetPipeline(pipeline.Get())

	if b.Input != nil {
		bindGroup := ctx.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label:  "Bake",
			Layout: pipeline.BindGroupLayout(0),
			Entries: Sequential(
				BindingTextureView(b.Input.TextureView),
				BindingSampler(b.Input.Sampler),
			),
		})
		defer bindGroup.Release()

		pass.SetBindGroup(0, bindGroup, nil)
	}

	// the shaders read the cube face from the instance index
	pass.Draw(3, 1, 0, b.Layer)
	pass.End()

	ctx.Submit(enc.Finish(nil))
}

type bakePipeline struct {
	Shader, Entry  string
	Formats        [2]wgpu.TextureFormat
	InputDimension wgpu.TextureViewDimension
}

func (p bakePipeline) Hash() Hash {
	h := HashFor[bakePipeline]()
	for _, char := range []byte(p.Shader + "/" + p.Entry) {
		h.Int(char)
	}
	h.Int(p.Formats[0])
	h.Int(p.Formats[1])
	h.Int(p.InputDimension)
	return h
}

func (p bakePipeline) Specialize(ctx PipelineContext) RenderPipelineDescriptor {
	module := ctx.Shader(p.Shader, shaderSource(p.Shader), ShaderValues{})

	var layout []wgpu.BindGroupLayoutDescriptor

	if p.InputDimension != wgpu.TextureViewDimensionUndefined {
		texture := BindingLayoutTexture2D(wgpu.TextureSampleTypeFloat, false)
		texture.Texture.ViewDimension = p.InputDimension

		layout = append(layout, SequentialLayout(texture, BindingLayoutSampler(wgpu.SamplerBindingTypeFiltering)))
	}

	var targets []wgpu.ColorTargetState
	for _, format := range p.Formats {
		if format != wgpu.TextureFormatUndefined {
			targets = append(targets, wgpu.ColorTargetState{Format: format, WriteMask: wgpu.ColorWriteMaskAll})
		}
	}

	return RenderPipelineDescriptor{
		Label:       fmt.Sprintf("Bake %s", p.Entry),
		Layout:      layout,
		Vertex:      FullscreenShaderVertexState(module),
		Fragment:    &wgpu.FragmentState{Module: module, EntryPoint: p.Entry, Targets: targets},
		Multisample: wgpu.MultisampleState{Count: 1, Mask: 0xffffffff},
	}
}

func drawPlanetSystem(
	ctx *RenderContext,
	pipelines *PipelineCache,
	textures *planetTextures,
	viewBindGroup ViewBindGroup,
	viewQuery ViewQuery[struct {
		ViewOffset DynamicOffset[ViewUniforms]
		Target     *ViewTarget
	}],
) {
	if !textures.Ready {
		return
	}

	view := viewQuery.Get()

	pipeline := pipelines.Specialize(planetPipeline{Format: view.Target.Format})

	// anisotropic filtering keeps the surface sharp near the edge of the planet
	sampler := ctx.CreateSampler(wgpu.SamplerDescriptor{
		Label:         "Planet",
		AddressModeU:  wgpu.AddressModeClampToEdge,
		AddressModeV:  wgpu.AddressModeClampToEdge,
		AddressModeW:  wgpu.AddressModeClampToEdge,
		MagFilter:     wgpu.FilterModeLinear,
		MinFilter:     wgpu.FilterModeLinear,
		MipmapFilter:  wgpu.MipmapFilterModeLinear,
		MaxAnisotropy: 8,
	})

	bindGroup := ctx.CreateBindGroup(&wgpu.BindGroupDescriptor{
		Label:  "Planet",
		Layout: pipeline.BindGroupLayout(1),
		Entries: Sequential(
			BindingSampler(sampler),
			BindingTextureView(textures.Transmittance.TextureView),
			BindingTextureView(textures.MultiScatter.TextureView),
			BindingTextureView(textures.Color.TextureView),
			BindingTextureView(textures.Light.TextureView),
			BindingTextureView(textures.Clouds.TextureView),
			BindingTextureView(textures.Nebula.TextureView),
		),
	})
	defer bindGroup.Release()

	enc := ctx.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "Planet"})
	defer enc.Release()

	pass := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		Label:            "Planet",
		ColorAttachments: []wgpu.RenderPassColorAttachment{view.Target.Attachment()},
	})

	pass.SetPipeline(pipeline.Get())
	pass.SetBindGroup(0, viewBindGroup.BindGroup, []uint32{view.ViewOffset.Offset})
	pass.SetBindGroup(1, bindGroup, nil)
	pass.Draw(3, 1, 0, 0)
	pass.End()

	ctx.Submit(enc.Finish(nil))
}

type planetPipeline struct {
	Format wgpu.TextureFormat
}

func (p planetPipeline) Hash() Hash {
	h := HashFor[planetPipeline]()
	h.Int(p.Format)
	return h
}

func (p planetPipeline) Specialize(ctx PipelineContext) RenderPipelineDescriptor {
	module := ctx.Shader("Planet", shaderSource("planet"), ShaderValues{})

	return RenderPipelineDescriptor{
		Label: "Planet",
		Layout: []wgpu.BindGroupLayoutDescriptor{
			ViewBindGroupLayout,
			SequentialLayout(
				BindingLayoutSampler(wgpu.SamplerBindingTypeFiltering),
				BindingLayoutTexture2D(wgpu.TextureSampleTypeFloat, false),
				BindingLayoutTexture2D(wgpu.TextureSampleTypeFloat, false),
				BindingLayoutTextureCube(wgpu.TextureSampleTypeFloat, false),
				BindingLayoutTextureCube(wgpu.TextureSampleTypeFloat, false),
				BindingLayoutTextureCube(wgpu.TextureSampleTypeFloat, false),
				BindingLayoutTextureCube(wgpu.TextureSampleTypeFloat, false),
			),
		},
		Vertex: FullscreenShaderVertexState(module),
		Fragment: &wgpu.FragmentState{
			Module:     module,
			EntryPoint: "fragment",
			Targets:    []wgpu.ColorTargetState{{Format: p.Format, WriteMask: wgpu.ColorWriteMaskAll}},
		},
		Multisample: wgpu.MultisampleState{Count: 1, Mask: 0xffffffff},
	}
}

// fadeInSystem raises the exposure from black once the planet is baked.
func fadeInSystem(
	vt VirtualTime,
	textures *planetTextures,
	progress *Local[float32],
	cameras Query[struct{ Grading *ColorGrading }],
) {
	if textures.Ready {
		// the first frames after baking can be long, don't skip the fade
		progress.Value = min(1, progress.Value+min(vt.DeltaSecs, 0.05)/fadeInSeconds)
	}

	if shared.InTesting {
		progress.Value = 1
	}

	for camera := range cameras.Items() {
		remaining := 1 - progress.Value
		camera.Grading.Global.Exposure = exposure - 12*remaining*remaining
		camera.Grading.Global.PostSaturation = 1.1
	}
}

// exposure in stops
const exposure = 0.45
