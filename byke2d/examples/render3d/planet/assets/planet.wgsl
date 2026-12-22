import package::byke::globals;
import package::byke::fullscreen;
import package::planet::atmosphere;

@group(1) @binding(0) var planet_sampler: sampler;
@group(1) @binding(1) var transmittance_table: texture_2d<f32>;
@group(1) @binding(2) var multi_scatter_table: texture_2d<f32>;
@group(1) @binding(3) var color_map: texture_cube<f32>;
@group(1) @binding(4) var light_map: texture_cube<f32>;
@group(1) @binding(5) var cloud_map: texture_cube<f32>;
@group(1) @binding(6) var nebula_map: texture_cube<f32>;

const PI: f32 = 3.14159265359;
const SUN: vec3f = atmosphere::SUN;
const SUN_LIGHT: vec3f = atmosphere::SUN_LIGHT;

// the clouds live between these two radii
const CLOUD_BOTTOM: f32 = 1.0030;
const CLOUD_TOP: f32 = 1.0125;
const CLOUD_DENSITY: f32 = 2600.0;

@vertex
fn fullscreen_vertex_shader(@builtin(vertex_index) vertex_index: u32) -> fullscreen::FullscreenVertexOutput {
    return fullscreen::vertex(vertex_index);
}

@fragment
fn fragment(in: fullscreen::FullscreenVertexOutput) -> @location(0) vec4f {
    let origin = globals::view.camera_position;
    let ray = view_ray(in.uv);
    // angle covered by one pixel
    let pixel = 2.0 * globals::view.camera_to_screen_inv[1][1] / globals::view.viewport.w;

    var color = vec3f(0.0);

    let air = atmosphere::sphere(origin, ray, atmosphere::TOP);
    if air.x > air.y {
        color = background(ray, pixel);
    } else {
        // interleaved gradient noise hides the steps of the ray marching
        let jitter = fract(52.9829189 * fract(dot(in.position.xy, vec2f(0.06711056, 0.00583715))));

        let ground = atmosphere::sphere(origin, ray, 1.0);
        let hits_ground = ground.x < ground.y;

        var behind: vec3f;
        var end = air.y;
        if hits_ground {
            end = ground.x;
            behind = shade_ground(origin, ray, ground.x, pixel);
        } else {
            behind = background(ray, pixel);
        }

        let clouds = march_clouds(origin, ray, hits_ground, pixel, jitter);

        // air in front of the clouds, then the clouds, then the air behind them
        let far = scatter(origin, ray, clouds.depth, end, 5, hits_ground);
        color = far.light + far.transmittance * behind;
        color = clouds.light + clouds.transmittance * color;

        let near = scatter(origin, ray, air.x, clouds.depth, 10, true);
        color = near.light + near.transmittance * color;
    }

    color += sun_glare(origin, ray);

    return vec4f(color, 1.0);
}

fn view_ray(uv: vec2f) -> vec3f {
    let position = globals::view.camera_to_screen_inv * vec4f(uv * vec2f(2.0, -2.0) + vec2f(-1.0, 1.0), 1.0, 1.0);
    return normalize((globals::view.world_to_camera_inv * vec4f(position.xyz / position.w, 0.0)).xyz);
}

// ---------------------------------------------------------------- atmosphere

// sun light that reaches a point, relative to the light outside of the atmosphere
fn sun_transmittance(radius: f32, mu: f32) -> vec3f {
    let uv = (atmosphere::transmittance_uv(radius, mu) * vec2f(255.0, 63.0) + 0.5) / vec2f(256.0, 64.0);
    return textureSampleLevel(transmittance_table, planet_sampler, uv, 0.0).rgb
        * atmosphere::sun_above_horizon(radius, mu);
}

// light that was scattered more than once
fn multi_scatter(radius: f32, mu: f32) -> vec3f {
    let uv = vec2f(mu * 0.5 + 0.5, saturate((radius - 1.0) / (atmosphere::TOP - 1.0)));
    return textureSampleLevel(multi_scatter_table, planet_sampler, (uv * 31.0 + 0.5) / 32.0, 0.0).rgb;
}

struct Scatter {
    light: vec3f,
    transmittance: vec3f,
}

// Light scattered by the air between two distances. The steps are shortest at the end
// if the ray goes down, and at the lowest point if it passes the planet.
fn scatter(origin: vec3f, ray: vec3f, start: f32, end: f32, steps: i32, down: bool) -> Scatter {
    let cos_theta = dot(ray, SUN);
    let phase_rayleigh = atmosphere::phase_rayleigh(cos_theta);
    let phase_mie = atmosphere::phase_mie(cos_theta);

    var light = vec3f(0.0);
    var transmittance = vec3f(1.0);

    var t = start;
    for (var i = 1; i <= steps; i++) {
        let s = f32(i) / f32(steps);
        let next = mix(start, end, select(s * s, 1.0 - (1.0 - s) * (1.0 - s), down));
        let dt = next - t;

        let p = origin + ray * (t + 0.5 * dt);
        let radius = length(p);
        let mu = dot(p, SUN) / radius;
        t = next;

        let medium = atmosphere::medium_at(radius - 1.0);
        let step_transmittance = exp(-medium.extinction * dt);

        var source = (medium.rayleigh * phase_rayleigh + medium.mie * phase_mie) * sun_transmittance(radius, mu);
        source += (medium.rayleigh + medium.mie) * multi_scatter(radius, mu);
        source *= SUN_LIGHT;

        // airglow, a faint green line above the night side
        let glow = (radius - 1.026) / 0.0028;
        source += vec3f(0.05, 0.20, 0.10) * exp(-glow * glow);

        light += transmittance * source * (1.0 - step_transmittance) / max(medium.extinction, vec3f(1e-5));
        transmittance *= step_transmittance;
    }

    return Scatter(light, transmittance);
}

// light of the blue sky on a surface that looks up
fn sky_light(mu: f32) -> vec3f {
    let day = smoothstep(-0.16, 0.45, mu);
    return SUN_LIGHT * mix(vec3f(0.05, 0.055, 0.075), vec3f(0.055, 0.095, 0.165), day) * day;
}

// ---------------------------------------------------------------- clouds

struct Clouds {
    light: vec3f,
    transmittance: f32,
    // average distance to the visible part of the clouds
    depth: f32,
}

// The clouds drift slowly around the planet.
fn to_cloud_space(v: vec3f) -> vec3f {
    let angle = globals::globals.time * 0.0035;
    let c = cos(angle);
    let s = sin(angle);
    return vec3f(c * v.x + s * v.z, v.y, c * v.z - s * v.x);
}

// p is in cloud space
fn cloud_density(p: vec3f, lod: f32) -> f32 {
    let radius = length(p);
    let height = (radius - CLOUD_BOTTOM) / (CLOUD_TOP - CLOUD_BOTTOM);
    if height < 0.0 || height > 1.0 {
        return 0.0;
    }

    let cover = textureSampleLevel(cloud_map, planet_sampler, p, lod).rg;

    // the cover is the height of the top of the cloud
    let thick = smoothstep(0.0, 0.14, 0.04 + cover.r * 0.95 - height) * smoothstep(0.0, 0.05, cover.r);
    let layer = (height - 0.82) / 0.09;
    let thin = cover.g * cover.g * 0.085 * exp(-layer * layer);
    return thick * (0.10 + 1.1 * cover.r * cover.r) + thin;
}

fn march_clouds(origin_world: vec3f, ray_world: vec3f, hits_ground: bool, pixel: f32, jitter: f32) -> Clouds {
    let outer = atmosphere::sphere(origin_world, ray_world, CLOUD_TOP);
    if outer.x > outer.y {
        // the air is split at the lowest point of the ray
        return Clouds(vec3f(0.0), 1.0, -dot(origin_world, ray_world));
    }

    let start = outer.x;
    var end = outer.y;
    if hits_ground {
        end = atmosphere::sphere(origin_world, ray_world, CLOUD_BOTTOM).x;
    }

    let origin = to_cloud_space(origin_world);
    let ray = to_cloud_space(ray_world);
    let sun = to_cloud_space(SUN);

    let texels = f32(textureDimensions(cloud_map).x) * 0.64;
    let lod = log2(max(1.0, start * pixel * texels));

    // more steps where the ray passes the layer at a shallow angle
    let steps = i32(clamp((end - start) / (CLOUD_TOP - CLOUD_BOTTOM) * 11.0, 11.0, 48.0));
    let dt = (end - start) / f32(steps);

    let cos_theta = dot(ray_world, SUN);
    // forward scattering lights the edges of clouds in front of the sun
    let phase = 0.72 + 0.28 * phase_hg(cos_theta, 0.72);
    let phase_soft = 0.85 + 0.15 * phase_hg(cos_theta, 0.35);

    var light = vec3f(0.0);
    var transmittance = 1.0;
    var depth = 0.0;
    var weight = 0.0;

    for (var i = 0; i < steps; i++) {
        let t = start + (f32(i) + 0.3 + 0.4 * jitter) * dt;
        let p = origin + ray * t;
        let density = cloud_density(p, lod);
        if density <= 0.001 {
            continue;
        }

        let radius = length(p);
        let mu = dot(p, sun) / radius;

        // shadow of the cloud on itself, with growing steps towards the sun
        var shadow = 0.0;
        var previous = 0.0;
        // no light to block at night
        for (var j = 1; j <= 4 && mu > -0.16; j++) {
            let distance = 0.0007 * pow(2.2, f32(j)) * (0.9 + 0.2 * jitter);
            shadow += cloud_density(p + sun * distance, lod + f32(j) * 0.4) * (distance - previous);
            previous = distance;
        }
        shadow *= CLOUD_DENSITY;

        // the light that scatters many times goes deeper into the cloud
        let direct = 0.62 * exp(-shadow * 0.70) * phase + 0.28 * exp(-shadow * 0.16) * phase_soft + 0.10 * exp(-shadow * 0.035);

        let height = saturate((radius - CLOUD_BOTTOM) / (CLOUD_TOP - CLOUD_BOTTOM));
        var source = SUN_LIGHT * sun_transmittance(radius, mu) * direct * 0.25;
        source += sky_light(mu) * (0.45 + 0.55 * height) * 0.55;
        // star light
        source += vec3f(0.0085, 0.0125, 0.0220);

        let absorbed = 1.0 - exp(-density * CLOUD_DENSITY * dt);
        let visible = transmittance * absorbed;
        light += visible * source;
        depth += visible * t;
        weight += visible;
        transmittance *= 1.0 - absorbed;

        if transmittance < 0.01 {
            break;
        }
    }

    // without clouds, split the air in the middle of the layer
    let middle = 0.5 * (start + end);
    let depth_average = (depth + middle * 0.001) / (weight + 0.001);
    return Clouds(light, transmittance, depth_average);
}

// Henyey-Greenstein, 1 is isotropic
fn phase_hg(cos_theta: f32, g: f32) -> f32 {
    return (1.0 - g * g) / pow(1.0 + g * g - 2.0 * g * cos_theta, 1.5);
}

// how much sun light the clouds let through to a point on the ground
fn cloud_shadow(p: vec3f, mu: f32, lod: f32) -> f32 {
    let q = to_cloud_space(p);
    let sun = to_cloud_space(SUN);

    var depth = 0.0;
    for (var i = 0; i < 3; i++) {
        // distance to a shell in the lower part of the layer
        let radius = mix(CLOUD_BOTTOM, CLOUD_TOP, 0.15 + 0.25 * f32(i));
        let along = -mu + sqrt(max(0.0, mu * mu + radius * radius - 1.0));
        // longer than in reality, so the shadows are visible next to the clouds
        let at = normalize(q + sun * along * 2.0) * radius;
        depth += cloud_density(at, lod);
    }

    return exp(-depth * CLOUD_DENSITY * 0.0020) * 0.95 + 0.05;
}

// ---------------------------------------------------------------- ground

fn shade_ground(origin: vec3f, ray: vec3f, distance: f32, pixel: f32) -> vec3f {
    let p = normalize(origin + ray * distance);
    let cos_view = max(dot(p, -ray), 0.02);

    // size of the pixel on the ground, stretched away from the camera near the edge
    let footprint = distance * pixel;
    let side = normalize(cross(p, ray));
    let away = cross(side, p);
    let dx = side * footprint;
    let dy = away * footprint / cos_view;

    let color = textureSampleGrad(color_map, planet_sampler, p, dx, dy);
    let light = textureSampleGrad(light_map, planet_sampler, p, dx, dy);
    let water = color.a;

    let mu = dot(p, SUN);
    let lod = log2(max(1.0, footprint * f32(textureDimensions(cloud_map).x) * 0.64)) + 0.5;
    let shadow = cloud_shadow(p, mu, lod);
    let sun = SUN_LIGHT * sun_transmittance(1.0, mu) * shadow;
    let sky = sky_light(mu) * (0.35 + 0.65 * shadow);

    let land_light = sun * light.r * light.r + sky * light.g;
    let sea_light = sun * max(mu, 0.0) + sky;
    var result = color.rgb / PI * mix(land_light, sea_light, water);

    if water > 0.0 {
        result += water * reflect_on_water(p, ray, sun, mu, light.g);
    }

    // city lights
    let night = smoothstep(0.02, -0.14, mu);
    let city = light.b * light.b * (1.0 - water);
    result += night * city * mix(vec3f(1.0, 0.40, 0.10), vec3f(1.0, 0.74, 0.44), city) * 5.0;

    // star light
    result += color.rgb * vec3f(0.030, 0.045, 0.080);

    return result;
}

// The sun and the sky on the waves. The waves are far smaller than a pixel, so they
// only make the reflection wider, more where the wind is stronger.
fn reflect_on_water(p: vec3f, ray: vec3f, sun: vec3f, mu: f32, wind: f32) -> vec3f {
    let half_way = normalize(SUN - ray);
    let n_dot_h = max(dot(p, half_way), 0.0);
    let n_dot_v = max(dot(p, -ray), 0.01);
    let n_dot_l = max(mu, 0.0);

    let roughness = mix(0.05, 0.22, wind);
    let a2 = roughness * roughness;

    // calm water between the waves adds a small bright core
    let distribution = mix(ggx(n_dot_h, a2), ggx(n_dot_h, 0.0011), 0.10 * (1.0 - wind));
    let visibility = 0.5 / (n_dot_l * sqrt(n_dot_v * n_dot_v * (1.0 - a2) + a2) + n_dot_v * sqrt(n_dot_l * n_dot_l * (1.0 - a2) + a2) + 1e-4);
    let fresnel = 0.02 + 0.98 * pow(1.0 - max(dot(half_way, -ray), 0.0), 5.0);

    // brighter than in reality
    let glint = sun * distribution * visibility * fresnel * n_dot_l * 1.6;

    // rough water reflects less at shallow angles than a mirror
    let fresnel_sky = 0.02 + 0.55 * pow(1.0 - n_dot_v, 5.0);
    return glint + sky_light(mu) * fresnel_sky * 0.32;
}

fn ggx(n_dot_h: f32, a2: f32) -> f32 {
    let d = n_dot_h * n_dot_h * (a2 - 1.0) + 1.0;
    return a2 / (PI * d * d);
}

// ---------------------------------------------------------------- space

fn background(ray: vec3f, pixel: f32) -> vec3f {
    let nebula = textureSampleLevel(nebula_map, planet_sampler, ray, 0.0);

    var color = nebula.rgb * 0.55;
    color += stars(ray, 28.0, 0.45, 6.0, pixel);
    color += stars(ray, 90.0, 0.35 + 0.4 * nebula.a, 1.8, pixel);
    color += stars(ray, 230.0, 0.15 + 0.85 * nebula.a, 0.55, pixel);

    // the sun, a bit larger than from the earth
    let from_sun = acos(clamp(dot(ray, SUN), -1.0, 1.0));
    color += vec3f(1.0, 0.95, 0.88) * 420.0 * smoothstep(0.0055, 0.0045, from_sun);

    return color;
}

fn hash(p: vec3u) -> vec4f {
    var v = p * 1664525u + 1013904223u;
    v.x += v.y * v.z;
    v.y += v.z * v.x;
    v.z += v.x * v.y;
    v ^= v >> vec3u(16u);
    v.x += v.y * v.z;
    v.y += v.z * v.x;
    v.z += v.x * v.y;
    let w = v.x ^ (v.y >> 3u) ^ (v.z << 5u);
    return vec4f(vec4u(v, w) >> vec4u(8u)) / 16777216.0;
}

// One star per cell of a grid on the faces of a cube. Stars keep a size of about a
// pixel, so they are sharp at every resolution.
fn stars(ray: vec3f, cells: f32, amount: f32, brightness: f32, pixel: f32) -> vec3f {
    let a = abs(ray);
    var face = 0u;
    var uv: vec2f;
    var depth: f32;
    if a.x >= a.y && a.x >= a.z {
        face = select(0u, 1u, ray.x < 0.0);
        uv = ray.yz / a.x;
        depth = a.x;
    } else if a.y >= a.z {
        face = select(2u, 3u, ray.y < 0.0);
        uv = ray.xz / a.y;
        depth = a.y;
    } else {
        face = select(4u, 5u, ray.z < 0.0);
        uv = ray.xy / a.z;
        depth = a.z;
    }

    let grid = (uv * 0.5 + 0.5) * cells;
    let cell = floor(grid);
    let random = hash(vec3u(vec2u(cell), face + u32(cells) * 8u));
    if random.z > amount {
        return vec3f(0.0);
    }

    // stay away from the border of the cell
    let center = cell + 0.25 + 0.5 * random.xy;
    let distance = length(grid - center) / cells * 2.0 * depth / pixel;

    // few bright stars, many faint ones, dimmer if the pixel and so the star is large
    let magnitude = brightness * (0.06 + 0.94 * pow(random.w, 9.0)) * 0.00057 / pixel;
    let size = 0.62 + 0.35 * smoothstep(0.3, 2.0, magnitude);
    let shape = exp(-distance * distance / (2.0 * size * size));

    let temperature = fract(random.w * 41.0 + random.z * 13.0);
    var tint = mix(vec3f(1.0, 0.62, 0.36), vec3f(1.0, 0.95, 0.88), smoothstep(0.0, 0.45, temperature));
    tint = mix(tint, vec3f(0.55, 0.72, 1.0), smoothstep(0.5, 1.0, temperature));

    return tint * magnitude * shape;
}

// glare of the lens around the sun, the planet and its atmosphere block it
fn sun_glare(origin: vec3f, ray: vec3f) -> vec3f {
    let closest = origin + SUN * max(-dot(origin, SUN), 0.0);
    let behind = dot(origin, SUN) < 0.0;
    let altitude = length(closest);

    var visible = vec3f(1.0);
    if behind {
        // twice the way from the lowest point to the outside
        let half = sun_transmittance(max(altitude, 1.0), 0.0);
        visible = half * half * smoothstep(0.996, 1.004, altitude);
    }

    let cos_angle = clamp(dot(ray, SUN), -1.0, 1.0);
    let angle = acos(cos_angle);

    // rays from the blades of the aperture, and thinner uneven ones
    let to_sun = (globals::view.world_to_camera * vec4f(ray - SUN, 0.0)).xy;
    let turn = atan2(to_sun.y, to_sun.x);
    let blades = pow(abs(cos(turn * 3.0 + 0.4)), 90.0);
    let streaks = 0.5 + 0.25 * sin(turn * 17.0 + 1.0) + 0.25 * sin(turn * 29.0);

    // blue falls off faster, so the glare gets warmer towards the outside
    let falloff = vec3f(0.0040, 0.0030, 0.0021) / (angle * angle + vec3f(0.0011, 0.0010, 0.0009));
    let halo = falloff * (0.45 + 0.16 * streaks) + blades * falloff * 0.7 * smoothstep(0.22, 0.0, angle);
    return visible * halo * smoothstep(0.7, 0.0, angle);
}
