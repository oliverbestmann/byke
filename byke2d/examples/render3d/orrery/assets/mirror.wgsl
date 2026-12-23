import package::byke::mesh;
import package::byke::globals::view;

// Adds the image of the mirrored camera to the floor, see mirror.go.

struct MirrorMaterial {
    strength: f32,
}

@group(2) @binding(0)
var<storage, read> materials: array<MirrorMaterial>;
@group(2) @binding(1)
var texture: texture_2d<f32>;
@group(2) @binding(2)
var texture_sampler: sampler;

@vertex
fn vs_main(in: mesh::VertexInput) -> mesh::VertexOutput {
    return mesh::process_vertex(in);
}

@fragment
fn fs_main(in: mesh::VertexOutput) -> @location(0) vec4f {
    // the mirrored camera sees the room upside down
    var uv = (in.position.xy - view.viewport.xy) / view.viewport.zw;
    uv.y = 1.0 - uv.y;

    let size = vec2f(textureDimensions(texture));
    let direction = normalize(view.camera_position - in.position_world);
    let facing = clamp(direction.y, 0.0, 1.0);

    // polished stone is not perfectly flat, so the image is a bit blurry, and
    // blurrier along the view direction
    var color = vec3f(0.0);
    for (var i = -2; i <= 2; i++) {
        let offset = vec2f(0.0, f32(i) * 2.2) / size;
        let weight = array(0.12, 0.23, 0.3, 0.23, 0.12)[i + 2];
        color += textureSampleLevel(texture, texture_sampler, uv + offset, 1.0).rgb * weight;
    }

    let fresnel = 0.05 + 0.95 * pow(1.0 - facing, 5.0);
    return vec4f(color * fresnel * materials[in.material].strength, 1.0);
}
