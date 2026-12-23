import package::byke::mesh;
import package::byke::globals::view;

// Adds the image of the lit dust to the picture, see air.go.

struct HazeMaterial {
    strength: f32,
}

@group(2) @binding(0)
var<storage, read> materials: array<HazeMaterial>;
@group(2) @binding(1)
var texture: texture_2d<f32>;
@group(2) @binding(2)
var texture_sampler: sampler;

@vertex
fn vs_main(in: mesh::VertexInput) -> mesh::VertexOutput {
    // in front of everything
    var out = mesh::process_vertex(in);
    out.position = vec4f(sign(in.v_position.xy), 1.0, 1.0);
    return out;
}

@fragment
fn fs_main(in: mesh::VertexOutput) -> @location(0) vec4f {
    let uv = (in.position.xy - view.viewport.xy) / view.viewport.zw;
    let texel = 1.0 / vec2f(textureDimensions(texture));

    // each pixel of the image has sampled the light at other distances, so blur a bit
    var color = vec3f(0.0);
    for (var y = -1; y <= 1; y++) {
        for (var x = -1; x <= 1; x++) {
            let weight = f32((2 - abs(x)) * (2 - abs(y))) / 16.0;
            color += textureSampleLevel(texture, texture_sampler, uv + vec2f(f32(x), f32(y)) * texel, 0.0).rgb * weight;
        }
    }

    return vec4f(color * materials[in.material].strength, 1.0);
}
