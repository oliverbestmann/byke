import package::byke::globals::view;
import package::byke::lights;
import package::byke::mesh;

// Adds the light that dust in the air scatters towards the camera, see air.go.

struct AirMaterial {
    density: f32,
    // distance of the first slice, and between slices
    near: f32,
    thickness: f32,
}

@group(2) @binding(0)
var<storage, read> materials: array<AirMaterial>;

const PI = 3.14159265;

@vertex
fn vs_main(in: mesh::VertexInput) -> mesh::VertexOutput {
    let air = materials[in.i_material_index];
    let depth = air.near + air.thickness * (in.v_uv.x + 0.5);
    let corner = sign(in.v_position.xy);

    let projection = view.camera_to_screen;
    let position = vec4f(corner * depth / vec2f(projection[0][0], projection[1][1]), -depth, 1.0);

    var out = mesh::process_vertex(in);
    out.position = projection * position;
    out.position_world = (view.world_to_camera_inv * position).xyz;
    return out;
}

// Henyey-Greenstein phase function: dust scatters mostly forward
fn phase(cosine: f32, g: f32) -> f32 {
    let g2 = g * g;
    return (1.0 - g2) / (4.0 * PI * pow(1.0 + g2 - 2.0 * g * cosine, 1.5));
}

fn scatter(cosine: f32) -> f32 {
    return mix(phase(cosine, 0.0), phase(cosine, 0.65), 0.5);
}

@fragment
fn fs_main(in: mesh::VertexOutput) -> @location(0) vec4f {
    let air = materials[in.material];

    let ray = in.position_world - view.camera_position;
    let range = length(ray);
    let direction = ray / range;

    // the slice is as thick as the gap to the next slice
    let depth = air.near + air.thickness * (in.uv.x + 0.5);
    let step = air.thickness * range / depth;

    // sample somewhere in the slice to hide the steps
    let pixel = in.position.xy + in.uv.x * 17.3;
    let jitter = fract(52.9829189 * fract(dot(pixel, vec2f(0.06711056, 0.00583715)))) - 0.5;
    let position = in.position_world + direction * jitter * step;

    var light = vec3f(0.0);

    for (var i = 0u; i < lights::directional_lights.count; i++) {
        let sun = lights::directional_lights.lights[i];
        var lit = 1.0;
        @if(MESH_SHADOWS)
        lit = lights::directional_shadow(sun, position, vec3f(0.0));
        // exaggerated, the shaft of moonlight should be visible
        light += 1.3 * sun.color * lit * scatter(dot(sun.direction, direction)) * step;
    }

    for (var i = 0u; i < lights::point_lights.count; i++) {
        let lamp = lights::point_lights.lights[i];
        var lit = 1.0;

        // the small lights only matter in the air close to them
        if lamp.shadow_index < 0 {
            let away = distance(position, lamp.position) / 2.5;
            if away > 1.0 {
                continue;
            }
            lit = 1.0 - away * away;
        } else {
            @if(MESH_SHADOWS)
            lit = lights::point_shadow(lamp, position, vec3f(0.0));
        }

        // exact integral of 1/distance² over the part of the ray in this slice
        let to_lamp = lamp.position - view.camera_position;
        let closest = dot(to_lamp, direction);
        let height = max(0.02, sqrt(max(0.0, dot(to_lamp, to_lamp) - closest * closest)));
        let from_angle = atan((range - step * 0.5 - closest) / height);
        let to_angle = atan((range + step * 0.5 - closest) / height);
        let cosine = dot(normalize(position - lamp.position), direction);
        light += lamp.color * lit * scatter(cosine) * (to_angle - from_angle) / height;
    }

    return vec4f(light * air.density, 1.0);
}
