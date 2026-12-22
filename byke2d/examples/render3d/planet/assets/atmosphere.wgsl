// Constants and lookup functions of the atmosphere, after
// "A Scalable and Production Ready Sky and Atmosphere Rendering Technique" (Hillaire 2020).
//
// The planet has radius 1. The atmosphere is about four times as thick as the one of the
// earth, the real one would only be a few pixels wide. The densities are scaled down to
// keep the colors.

const PI: f32 = 3.14159265359;

// direction to the sun
const SUN: vec3f = vec3f(0.8137, 0.1710, 0.5556);

// light of the sun outside of the atmosphere
const SUN_LIGHT: vec3f = vec3f(1.0, 0.98, 0.95) * 4.6;

const TOP: f32 = 1.06;

const RAYLEIGH_HEIGHT: f32 = 0.0066;
const RAYLEIGH: vec3f = vec3f(0.050, 0.118, 0.290) / RAYLEIGH_HEIGHT;

const MIE_HEIGHT: f32 = 0.0026;
const MIE: f32 = 0.022 / MIE_HEIGHT;
const MIE_ABSORPTION: f32 = 0.0025 / MIE_HEIGHT;

const OZONE_CENTER: f32 = 0.020;
const OZONE_WIDTH: f32 = 0.012;
const OZONE: vec3f = vec3f(0.013, 0.037, 0.0017) / OZONE_WIDTH;

struct Medium {
    rayleigh: vec3f,
    mie: f32,
    extinction: vec3f,
}

fn medium_at(altitude: f32) -> Medium {
    let h = max(altitude, 0.0);
    let rayleigh = RAYLEIGH * exp(-h / RAYLEIGH_HEIGHT);
    let mie = exp(-h / MIE_HEIGHT);
    let ozone = max(0.0, 1.0 - abs(h - OZONE_CENTER) / OZONE_WIDTH);
    return Medium(rayleigh, MIE * mie, rayleigh + (MIE + MIE_ABSORPTION) * mie + OZONE * ozone);
}

// Entry and exit distance of a ray through a sphere around the origin, x > y on a miss.
fn sphere(origin: vec3f, direction: vec3f, radius: f32) -> vec2f {
    let b = dot(origin, direction);
    // distance of the ray to the center, more precise than b * b - c
    let closest = origin - b * direction;
    let h = radius * radius - dot(closest, closest);
    if h < 0.0 {
        return vec2f(1.0, -1.0);
    }

    let s = sqrt(h);
    return vec2f(-b - s, -b + s);
}

// longest horizontal distance through the atmosphere
const HORIZON: f32 = 0.35156792799;

// texture coordinates of the transmittance table, for a point at the given radius
// and the cosine between the up direction and the ray
fn transmittance_uv(radius: f32, mu: f32) -> vec2f {
    let rho = sqrt(max(0.0, radius * radius - 1.0));
    let discriminant = radius * radius * (mu * mu - 1.0) + TOP * TOP;
    let d = max(0.0, -radius * mu + sqrt(max(0.0, discriminant)));
    let d_min = TOP - radius;
    let d_max = rho + HORIZON;
    return vec2f((d - d_min) / (d_max - d_min), rho / HORIZON);
}

// how much of the sun disc is above the horizon
fn sun_above_horizon(radius: f32, mu: f32) -> f32 {
    let sin_horizon = 1.0 / radius;
    let cos_horizon = -sqrt(max(0.0, 1.0 - sin_horizon * sin_horizon));
    return smoothstep(-0.012, 0.012, mu - cos_horizon);
}

fn phase_rayleigh(cos_theta: f32) -> f32 {
    return 3.0 / (16.0 * PI) * (1.0 + cos_theta * cos_theta);
}

fn phase_mie(cos_theta: f32) -> f32 {
    const g = 0.85;
    const k = 3.0 / (8.0 * PI) * (1.0 - g * g) / (2.0 + g * g);
    return k * (1.0 + cos_theta * cos_theta) / pow(1.0 + g * g - 2.0 * g * cos_theta, 1.5);
}
