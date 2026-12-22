import package::byke::fullscreen;
import package::planet::atmosphere;

@group(0) @binding(0) var transmittance_table: texture_2d<f32>;
@group(0) @binding(1) var table_sampler: sampler;

@vertex
fn fullscreen_vertex_shader(@builtin(vertex_index) vertex_index: u32) -> fullscreen::FullscreenVertexOutput {
    return fullscreen::vertex(vertex_index);
}

// light that arrives through the atmosphere, by altitude and direction
@fragment
fn transmittance(in: fullscreen::FullscreenVertexOutput) -> @location(0) vec4f {
    // from pixel centers to 0..1
    let uv = (in.position.xy - 0.5) / vec2f(255.0, 63.0);

    let rho = atmosphere::HORIZON * uv.y;
    let radius = sqrt(rho * rho + 1.0);
    let d_min = atmosphere::TOP - radius;
    let d_max = rho + atmosphere::HORIZON;
    let d = d_min + uv.x * (d_max - d_min);

    var mu = 1.0;
    if d > 0.0 {
        mu = clamp((atmosphere::HORIZON * atmosphere::HORIZON - rho * rho - d * d) / (2.0 * radius * d), -1.0, 1.0);
    }

    const steps = 64;
    var depth = vec3f(0.0);
    for (var i = 0; i < steps; i++) {
        let t = d * (f32(i) + 0.5) / f32(steps);
        let r = sqrt(t * t + 2.0 * radius * mu * t + radius * radius);
        depth += atmosphere::medium_at(r - 1.0).extinction * d / f32(steps);
    }

    return vec4f(exp(-depth), 1.0);
}

fn sun_transmittance(radius: f32, mu: f32) -> vec3f {
    let uv = (atmosphere::transmittance_uv(radius, mu) * vec2f(255.0, 63.0) + 0.5) / vec2f(256.0, 64.0);
    return textureSampleLevel(transmittance_table, table_sampler, uv, 0.0).rgb
        * atmosphere::sun_above_horizon(radius, mu);
}

// Light that was scattered two or more times, by altitude (y) and height of the sun (x).
@fragment
fn multi_scatter(in: fullscreen::FullscreenVertexOutput) -> @location(0) vec4f {
    let uv = (in.position.xy - 0.5) / 31.0;

    let mu_sun = uv.x * 2.0 - 1.0;
    let radius = 1.0 + clamp(uv.y, 0.001, 0.999) * (atmosphere::TOP - 1.0);
    let origin = vec3f(0.0, radius, 0.0);
    let sun = vec3f(sqrt(max(0.0, 1.0 - mu_sun * mu_sun)), mu_sun, 0.0);

    var light = vec3f(0.0);
    var transfer = vec3f(0.0);

    const directions = 8;
    const steps = 20;

    for (var i = 0; i < directions; i++) {
        for (var j = 0; j < directions; j++) {
            let cos_theta = 1.0 - 2.0 * (f32(i) + 0.5) / f32(directions);
            let sin_theta = sqrt(1.0 - cos_theta * cos_theta);
            let phi = 2.0 * atmosphere::PI * (f32(j) + 0.5) / f32(directions);
            let direction = vec3f(sin_theta * cos(phi), cos_theta, sin_theta * sin(phi));

            var end = atmosphere::sphere(origin, direction, atmosphere::TOP).y;
            let ground = atmosphere::sphere(origin, direction, 1.0);
            let hits_ground = ground.x < ground.y && ground.x > 0.0;
            if hits_ground {
                end = ground.x;
            }

            let dt = end / f32(steps);
            var throughput = vec3f(1.0);

            for (var k = 0; k < steps; k++) {
                let p = origin + direction * (f32(k) + 0.5) * dt;
                let r = length(p);
                let medium = atmosphere::medium_at(r - 1.0);
                let scattering = medium.rayleigh + medium.mie;
                let step_transmittance = exp(-medium.extinction * dt);
                let integral = throughput * (1.0 - step_transmittance) / max(medium.extinction, vec3f(1e-6));

                light += integral * scattering * sun_transmittance(r, dot(p / r, sun)) / (4.0 * atmosphere::PI);
                transfer += integral * scattering;
                throughput *= step_transmittance;
            }

            if hits_ground {
                let normal = normalize(origin + direction * end);
                let mu = dot(normal, sun);
                light += throughput * sun_transmittance(1.0, mu) * max(mu, 0.0) * 0.15 / atmosphere::PI;
            }
        }
    }

    let count = f32(directions * directions);
    return vec4f(light / count / (1.0 - min(transfer / count, vec3f(0.95))), 1.0);
}
