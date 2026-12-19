// Opening one of Slopmaster's chests, drawn from the page's own sprites: the key goes in, the chest
// rattles, the lid kicks up, and what was inside arcs out, hangs in a row in its own colour and is collected.
// A pixelfx effect (same contract as the ones in /pixelfx/fx/); the pop on collection follows pickups/collect-burst.
import { Particles, Lights, P, Rng, fit, flare, clamp, smooth, ease, TAU, WHITE, hex, mix, scale } from "../../core/index.js";
import { glint, blobShadow, pool } from "../pickups/_lib.js";

export const meta = {
  name: "Chest loot",
  desc: "A key jabs into a chest, it rattles with light leaking from the seam, the lid kicks up and the loot arcs out to hang in a row, each piece lit in its own colour, then pops away.",
  tags: ["pickup", "chest", "loot", "reward", "one-shot"],
  size: [176, 132],
  origin: [88, 116],
  duration: 3.3,
  loop: false,
  fps: 30,
  bg: "ground",
  options: {
    // light out of the chest, dark to bright (gold; the page passes the chest's own colour)
    palette: ["#1e1206", "#4a2c08", "#86520c", "#c48412", "#f0b424", "#ffe066", "#fff6c4", "#ffffff"],
    chest: null,   // { w, h, px: Uint32Array } in pixelfx's colour layout (ImageData bytes); null draws a plain box;
                   // false leaves the chest out: the loot just pops out of the origin (a boss's drop)
    nudge: 0,      // the chest sits this many px left (-) or right of the origin; the loot still hangs centred
    key: null,     // the same, for the key or crowbar; null leaves it out
    keyTip: [4, 27], keyFlip: false, // where the key's working end is in its sprite, and whether to mirror it
    seam: 14,      // the first row of the chest's body: rows above it are the lid
    items: [{ color: "#b03ad8" }, { color: "#f08a24" }, { color: "#c8283c" }], // { sprite, color, rare }
    shadow: true,  // a blob shadow under the chest; false when it sits on something that isn't the ground (a page tile)
    plate: "#0b0d10", // a soft disc of this behind each piece of loot, so it reads over a busy page; null for none
    seed: 3,
  },
};

const T_JAB = 0.2, T_FLY = 0.44;
const RATTLES = [[T_JAB, 0.7], [0.4, 0.6], [0.56, 1]];
const ROW = 66; // how far above the floor the loot hangs (the middle of its sprites)

/** A plain box and orb, for when no sprite is given (the library's own previews). */
function standIn(w, h, fn) {
  const px = new Uint32Array(w * h);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) px[y * w + x] = fn(x, y) || 0;
  return { w, h, px };
}
const BOX = standIn(32, 32, (x, y) => {
  if (y < 8 || y > 27 || x < 2 || x > 29) return 0;
  if (y === 8 || y === 27 || x === 2 || x === 29) return hex("#1a1208");
  if (y === 14 || y === 15 || x === 7 || x === 24) return hex("#8a8a96");
  return hex(y < 14 ? "#a06a2c" : "#7a4a1c");
});
const orb = (c) => standIn(32, 32, (x, y) => {
  const d = Math.hypot(x - 15.5, y - 15.5);
  return d > 10 ? 0 : d > 9 ? scale(c, 0.3) : d < 4 && x < 15 && y < 15 ? mix(c, WHITE, 0.6) : d > 6.5 ? scale(c, 0.7) : c;
});

/** Half the larger side of what a sprite really draws, for sizing rings and glows to it. */
function radOf(s) {
  let x0 = s.w, x1 = -1, y0 = s.h, y1 = -1;
  for (let y = 0; y < s.h; y++) for (let x = 0; x < s.w; x++) if (s.px[y * s.w + x] >>> 24 > 127) { if (x < x0) x0 = x; if (x > x1) x1 = x; if (y < y0) y0 = y; if (y > y1) y1 = y; }
  return x1 < 0 ? 12 : Math.max(x1 - x0 + 1, y1 - y0 + 1) / 2;
}

/** The rows a sprite really uses: [first, last]. */
function rowsOf(s) {
  let a = s.h, b = -1;
  for (let y = 0; y < s.h; y++) for (let x = 0; x < s.w; x++) if (s.px[y * s.w + x] >>> 24 > 127) { if (y < a) a = y; if (y > b) b = y; }
  return b < 0 ? [0, s.h - 1] : [a, b];
}

/**
 * Stamp sprite s with its point (ax, ay) at local (x, y): scaled by k, turned by rot (radians), mirrored by
 * flip, rows y0..y1 only. white paints the silhouette white (the hero frame); a < 1 dithers it out.
 */
function stamp(p, s, x, y, { ax = s.w / 2, ay = s.h / 2, k = 1, rot = 0, flip = false, y0 = 0, y1 = s.h - 1, white = false, a = 1, edge = 0 } = {}) {
  const X = Math.round(x), Y = Math.round(y);
  if (k === 1 && rot === 0 && !flip) {
    // the usual case, pixel for pixel; `edge` paints the first row in that colour (the dissolve's hot edge)
    for (let sy = Math.max(0, y0); sy <= y1 && sy < s.h; sy++)
      for (let sx = 0; sx < s.w; sx++) {
        const c = s.px[sy * s.w + sx];
        if (c >>> 24 < 128) continue;
        const col = white ? WHITE : edge && sy === y0 ? edge : c | 0xff000000;
        if (a >= 1) p.px(X + sx - Math.round(ax), Y + sy - Math.round(ay), col);
        else p.dot(X + sx - Math.round(ax), Y + sy - Math.round(ay), col, a);
      }
    return;
  }
  const cs = Math.cos(rot), sn = Math.sin(rot), r = Math.ceil(Math.hypot(Math.max(ax, s.w - ax), Math.max(ay, s.h - ay)) * k) + 1;
  for (let dy = -r; dy <= r; dy++)
    for (let dx = -r; dx <= r; dx++) {
      // back from the picture to the sprite
      const ux = (dx + 0.5) / k, uy = (dy + 0.5) / k;
      let sx = ux * cs + uy * sn, sy = -ux * sn + uy * cs;
      if (flip) sx = -sx;
      sx = Math.floor(sx + ax), sy = Math.floor(sy + ay);
      if (sx < 0 || sy < y0 || sx >= s.w || sy > y1) continue;
      const c = s.px[sy * s.w + sx];
      if (c >>> 24 < 128) continue;
      if (a >= 1) p.px(X + dx, Y + dy, white ? WHITE : c | 0xff000000);
      else p.dot(X + dx, Y + dy, white ? WHITE : c | 0xff000000, a);
    }
}

/** A 1 px outline in c round sprite s stamped (unscaled) with its middle at (x, y). */
function halo(p, s, x, y, c, a = 1) {
  const X = Math.round(x - s.w / 2), Y = Math.round(y - s.h / 2), on = (i, j) => i >= 0 && j >= 0 && i < s.w && j < s.h && s.px[j * s.w + i] >>> 24 > 127;
  for (let j = -1; j <= s.h; j++)
    for (let i = -1; i <= s.w; i++)
      if (!on(i, j) && (on(i - 1, j) || on(i + 1, j) || on(i, j - 1) || on(i, j + 1))) p.dot(X + i, Y + j, c, a);
}

export function create(o) {
  const C = fit(o.palette, 8), R = new Rng(o.seed);
  const bare = o.chest === false, chest = o.chest || BOX, key = bare ? null : o.key, NX = bare ? 0 : clamp(Math.round(o.nudge || 0), -66, 66);
  // with no chest there's nothing to wait for: the loot is out at once and everything after comes sooner
  const T_OPEN = bare ? 0 : 0.74, T_COLLECT = T_OPEN + 1.71, T_FADE = T_OPEN + 1.21, ROW_Y = -ROW;
  const [, bottom] = rowsOf(chest), seam = clamp(Math.round(o.seam), 2, bottom - 2);
  const yOf = (row) => row - (bottom + 1);          // a chest sprite row in local space (the floor is y = 0)
  const MOUTH = bare ? -30 : yOf(seam), LOCK = yOf(seam + 3), TOP = rowsOf(chest)[0]; // bare: out of a boss's chest
  const ps = new Particles({ rng: R, ground: () => 0, sparks: [C[7], C[6], C[5], C[4]], haze: C[4] });
  const lights = new Lights(), DUST = hex("#5e5068");
  const n = o.items.length, gap = n > 3 ? 30 : 40;
  const loot = o.items.map((it, i) => {
    const c = hex(it.color || "#ffe066"), s = it.sprite || orb(c);
    return {
      s, rad: radOf(s), c, hi: mix(c, WHITE, 0.55), lo: scale(c, 0.55), rare: !!it.rare,
      tx: (i - (n - 1) / 2) * gap, t0: T_OPEN + 0.05 + i * 0.13, pop: T_COLLECT + i * 0.1, ph: R.range(0, TAU), landed: false, gone: false, trail: [],
    };
  });
  const rays = Array.from({ length: 7 }, (_, i) => {
    const u = (i / 6) * 2 - 1;
    return { a: u * 0.95 + R.range(-0.06, 0.06), len: R.range(40, 58) * (1.2 - 0.4 * Math.abs(u)), w: R.range(0.04, 0.08), f: R.range(5, 10), ph: R.range(0, TAU) };
  });
  const rings = [], PLATE = o.plate ? hex(o.plate) : 0;
  let t = 0, opened = false, jabbed = false;

  const shake = () => {
    let dx = 0, hop = 0;
    for (const [t0, s] of RATTLES) {
      const u = t - t0;
      if (u < 0 || u > 0.16) continue;
      dx += Math.sin(u * 95) * 1.7 * s * (1 - u / 0.16);
      if (u < 0.05 && s > 0.65) hop = 1;
    }
    if (t >= T_OPEN && t < T_OPEN + 0.07) hop = 2;
    return { dx: Math.round(dx), hop };
  };
  // the lid: creeps off the seam under strain, then springs up and settles open
  const lift = () => {
    if (t < T_OPEN) return Math.round(1.2 * smooth(T_OPEN - 0.12, T_OPEN, t));
    const u = t - T_OPEN;
    return Math.round(6 * (1 - Math.exp(-13 * u) * Math.cos(21 * u)) + 1);
  };
  const inner = () => {
    if (t < T_OPEN) {
      let k = 0.5 * smooth(T_JAB, T_OPEN, t);
      for (const [t0, s] of RATTLES) if (t > t0) k += 0.5 * s * Math.exp(-(t - t0) * 9);
      return k;
    }
    return (0.6 + 0.4 * Math.exp(-(t - T_OPEN) * 5)) * (1 - smooth(T_FADE - 0.5, T_FADE + 0.2, t));
  };
  // where a piece of loot is at time t: out of the mouth on an arc, overshooting its place a little
  const place = (it) => {
    const u = clamp((t - it.t0) / T_FLY), e = ease.outCubic(u), back = 1 + 2.2 * Math.pow(u - 1, 3) + 1.2 * Math.pow(u - 1, 2);
    const bob = it.landed ? Math.round(1.4 * Math.sin((t - it.t0) * 3.6 + it.ph)) : 0;
    return { x: NX + (it.tx - NX) * e, y: MOUTH - 4 + (ROW_Y - (MOUTH - 4)) * back + bob, u };
  };

  return {
    update(dt) {
      t += dt;
      if (bare) jabbed = true;
      if (!jabbed && t >= T_JAB) {
        jabbed = true;
        lights.add(NX, LOCK, 14, WHITE, 0.5, 0.1);
        for (let i = 0; i < 4; i++) ps.spawn(P.SPARK, NX + R.range(-2, 2), LOCK, R.range(-90, 90), -R.range(40, 130), R.range(0.1, 0.2));
      }
      for (const [t0, s] of RATTLES)
        if (!bare && t - dt < t0 + 0.03 && t >= t0 + 0.03)
          for (let i = 0; i < 4; i++) {
            const sd = i % 2 ? 1 : -1;
            ps.spawn(P.DUST, NX + sd * R.range(12, 16), -1, sd * R.range(20, 50), -R.range(2, 8), R.range(0.3, 0.5), DUST, R.range(1.2, 2.2) * s);
          }
      if (t > T_JAB && t < T_OPEN && R.chance(inner() * 0.1)) {
        const x = R.range(-13, 13);
        ps.spawn(P.STAR, NX + x, MOUTH, x * 1.5, -R.range(8, 30), R.range(0.3, 0.6), R.chance(0.5) ? C[6] : C[5], R.range(0.4, 1.2));
      }
      if (!opened && t >= T_OPEN) {
        opened = true;
        lights.add(NX, MOUTH - 6, bare ? 40 : 70, C[5], 0.5, 0.7);
        lights.add(NX, MOUTH - 4, 24, WHITE, 0.4, 0.1);
        for (let i = 0; i < 9; i++) {
          const a = -Math.PI / 2 + R.range(-1.1, 1.1), sp = R.range(120, 260);
          ps.spawn(P.SPARK, NX + R.range(-10, 10), MOUTH - 1, Math.cos(a) * sp, Math.sin(a) * sp, R.range(0.12, 0.28));
        }
        for (let i = 0; i < (bare ? 0 : 8); i++) {
          const s = R.sign();
          ps.spawn(P.DUST, NX + s * R.range(12, 17), -1, s * R.range(30, 80), -R.range(2, 10), R.range(0.4, 0.7), DUST, R.range(1.6, 3));
        }
      }
      if (!bare && t > T_OPEN && t < T_FADE && R.chance(0.2)) ps.spawn(P.EMBER, NX + R.range(-11, 11), MOUTH - 2, R.range(-12, 12), -R.range(25, 60), R.range(0.7, 1.3), C[5], R.range(0.8, 1.6));
      for (const it of loot) {
        if (it.gone || t < it.t0) continue;
        const q = place(it);
        if (!it.landed) {
          it.trail.unshift([q.x, q.y]);
          if (it.trail.length > 5) it.trail.pop();
          if (q.u >= 1) {
            it.landed = true;
            rings.push({ x: it.tx, y: ROW_Y, t0: t, c: it.c, hi: it.hi, r0: it.rad * 0.5, r: it.rad + 6 });
            lights.add(it.tx, ROW_Y, it.rad + 16, it.c, 0.7, 0.35);
            for (let i = 0; i < 6; i++) {
              const a = R.range(0, TAU), sp = R.range(40, 90);
              ps.spawn(P.STAR, it.tx + Math.cos(a) * it.rad * 0.7, ROW_Y + Math.sin(a) * it.rad * 0.7, Math.cos(a) * sp, Math.sin(a) * sp - 10, R.range(0.3, 0.6), i % 2 ? it.hi : WHITE, R.range(0.6, 1.6));
            }
          }
        } else if (t < it.pop && R.chance(it.rare ? 0.16 : 0.05)) {
          const a = R.range(0, TAU), d = it.rad + R.range(-2, 6);
          ps.spawn(P.STAR, it.tx + Math.cos(a) * d, q.y + Math.sin(a) * d, 0, -R.range(4, 12), R.range(0.3, 0.6), R.chance(0.5) ? WHITE : it.hi, R.range(0.6, 1.8));
        }
        if (t >= it.pop + 0.1) {
          it.gone = true;
          rings.push({ x: it.tx, y: q.y, t0: t, c: it.c, hi: it.hi, r0: 4, r: it.rad });
          lights.add(it.tx, q.y, it.rad + 12, it.c, 0.8, 0.3);
          for (let i = 0; i < 7; i++) {
            const a = (i / 7) * TAU + R.range(-0.3, 0.3), sp = R.range(50, 110);
            ps.spawn(P.STAR, it.tx, q.y, Math.cos(a) * sp, Math.sin(a) * sp - 15, R.range(0.3, 0.55), i % 3 ? it.hi : WHITE, R.range(0.7, 1.8));
          }
        }
      }
      for (let i = rings.length - 1; i >= 0; i--) if (t - rings[i].t0 > 0.32) rings.splice(i, 1);
      ps.update(dt);
      lights.update(dt);
    },
    drawBack(p) {
      // a soft plate behind each piece once it's out, so it reads over the page's text
      if (PLATE)
        for (const it of loot) {
          if (it.gone || t < it.t0) continue;
          const q = place(it), k = it.landed ? 1 - smooth(it.pop, it.pop + 0.1, t) : q.u * q.u;
          p.disc(it.landed ? it.tx : q.x, q.y, (it.rad + 7) * (it.landed ? 1 : q.u), PLATE, (d) => 0.72 * k * (d < 0.7 ? 1 : (1 - d) / 0.3));
        }
      // light behind a rare find: slow turning rays in its colour
      for (const it of loot) {
        if (!it.rare || !it.landed || it.gone) continue;
        const q = place(it), k = smooth(0, 0.25, t - it.t0 - T_FLY) * (1 - smooth(it.pop - 0.2, it.pop, t));
        for (let i = 0; i < 10; i++) {
          const a = (i / 10) * TAU + t * 0.7, len = it.rad * (i % 2 ? 1.25 : 1.7) + 2 * Math.sin(t * 5 + i);
          p.glowLine(it.tx + Math.cos(a) * it.rad * 0.6, q.y + Math.sin(a) * it.rad * 0.6, it.tx + Math.cos(a) * len, q.y + Math.sin(a) * len, 3, i % 2 ? it.c : it.hi, 0.42 * k);
        }
        p.glowRing(it.tx, q.y, it.rad * 1.1, 8, it.c, 0.22 * k);
      }
      if (!bare && o.shadow !== false && t < T_FADE + 0.2) blobShadow(p, NX, 17, 1 - smooth(T_FADE, T_FADE + 0.2, t));
      ps.draw(p, "back");
    },
    draw(p) {
      const g = bare ? 0 : inner(), sh = shake(), up = lift(), open = t >= T_OPEN;
      sh.dx += NX;
      const gone = clamp((t - T_FADE) / 0.3);                // the empty chest burns away from the lid down
      pool(p, NX, 0, 30 + 10 * g, 4, C[4], (0.1 + 0.18 * (open ? 1 : 0)) * g);
      p.glow(NX, MOUTH - 4, 24 + 8 * g, C[4], (0.1 + 0.2 * (open ? 1 : 0)) * g);
      // the rays out of the open chest
      if (open && !bare)
        for (const r of rays) {
          const u = t - T_OPEN, k = ease.outCubic(clamp(u / 0.1)) * (1 - smooth(0.7, 1.3, u)) * (0.72 + 0.28 * Math.sin(t * r.f + r.ph));
          if (k <= 0.01) continue;
          const ox = NX + Math.sin(r.a) * 8, oy = MOUTH - 2, dx = Math.sin(r.a), dy = -Math.cos(r.a), len = r.len, tw = Math.tan(r.w);
          const x1 = ox + dx * len, y1 = oy + dy * len;
          p.shade(Math.min(ox, x1) - 8, Math.min(oy, y1) - 8, Math.max(ox, x1) + 8, Math.max(oy, y1) + 8, (x, y, out) => {
            const rx = x - ox, ry = y - oy, d = rx * dx + ry * dy;
            if (d < 0 || d > len) return;
            const q = Math.abs(rx * dy - ry * dx), hw = 0.6 + d * tw, f = q < hw ? 1 - 0.35 * (q / hw) : 0.65 * (1 - (q - hw) / 1.6);
            if (f <= 0) return;
            out.l = q < hw * 0.45 ? C[6] : C[5];
            out.k = k * 0.55 * f * Math.pow(1 - d / len, 1.4) * smooth(5, 14, d);
          });
        }
      if (gone < 1 && !bare) {
        const a = 1, top = MOUTH - up, cut = gone > 0 ? Math.round(TOP - up + gone * (bottom + 1 - TOP + up)) : -99, hot = C[6];
        // inside: dark at the back, the glow of what's in it
        if (up > 0)
          for (let y = Math.max(top, yOf(cut)); y < MOUTH; y++)
            for (let x = -13; x <= 12; x++) p.dot(x + sh.dx, y - sh.hop, y === top ? C[1] : open && y >= MOUTH - 2 ? C[clamp(Math.round(4 + g * 2.4), 0, 7)] : C[clamp(Math.round(2 + g * 2), 0, 6)], a);
        // the body, then the lid sitting on (or over) it; white for the frame it bursts
        const white = open && t < T_OPEN + 0.05;
        stamp(p, chest, sh.dx, -sh.hop, { ax: chest.w / 2, ay: bottom + 1, y0: Math.max(seam, cut), white, a, edge: cut > seam ? hot : 0 });
        if (cut + up < seam) stamp(p, chest, sh.dx, -sh.hop - up, { ax: chest.w / 2, ay: bottom + 1, y0: Math.max(0, cut + up), y1: seam - 1, white, a, edge: cut + up > TOP ? hot : 0 });
        if (gone > 0 && R.chance(0.5)) ps.spawn(P.EMBER, R.range(-13, 13), yOf(cut), R.range(-20, 20), -R.range(14, 40), R.range(0.3, 0.6), C[5], R.range(0.5, 1.1));
        // light leaking from the seam before it opens
        if (!open && g > 0.2) {
          p.glowLine(NX - 12, MOUTH - sh.hop, NX + 12, MOUTH - sh.hop, 5, C[5], 0.3 * g);
          p.line(-11 + sh.dx, MOUTH - sh.hop - up, 10 + sh.dx, MOUTH - sh.hop - up, (u) => (Math.abs(u - 0.5) < 0.2 ? WHITE : C[6]), (u) => (g - 0.2) * 2 * (1 - Math.abs(u - 0.5) * 0.9));
        }
      }
      // the key: in from the upper right, a jab at the lock, a twist, then flung off as the lid goes
      if (key && t < T_OPEN + 0.45) {
        const tip = o.keyTip;
        let x, y, rot = 0, a = 1;
        if (t < T_JAB) {
          const u = ease.inCubic(t / T_JAB);
          (x = NX + 26 * (1 - u)), (y = LOCK - 30 * (1 - u)), (rot = -0.5 * (1 - u));
        } else if (t < T_OPEN) {
          (x = sh.dx), (y = LOCK - sh.hop), (rot = 0.45 * Math.sin(smooth(T_JAB + 0.05, T_OPEN - 0.05, t) * Math.PI * 1.5));
        } else {
          const u = t - T_OPEN;
          (x = NX + 70 * u + 6), (y = LOCK - 150 * u + 380 * u * u), (rot = 14 * u), (a = 1 - smooth(0.2, 0.45, u));
        }
        stamp(p, key, x, y, { ax: tip[0], ay: tip[1], rot, flip: o.keyFlip, a });
      }
      if (open && t < T_OPEN + 0.2) {
        const a = (t - T_OPEN) / 0.2;
        flare(p, NX, MOUTH - 3, (bare ? 14 : 24) * Math.pow(1 - a, 1.4), 1 - a, C);
      }
      // the loot
      for (const it of loot) {
        if (it.gone || t < it.t0) continue;
        const q = place(it), pu = t - it.pop;
        if (!it.landed) {
          it.trail.forEach(([x, y], i) => i > 0 && p.dot(x, y + 4, i < 3 ? it.hi : it.c, 1 - i / 5));
          const k = q.u < 0.2 ? 0.25 : q.u < 0.4 ? 0.5 : q.u < 0.62 ? 0.75 : 1;
          stamp(p, it.s, q.x, q.y, { k, white: q.u < 0.22 });
          p.glow(q.x, q.y, 12, it.c, 0.3);
          continue;
        }
        const since = t - it.t0 - T_FLY;
        p.glowRing(it.tx, q.y, it.rad, 10, it.c, 0.22 + 0.06 * Math.sin(t * 5 + it.ph));
        if (pu > 0) stamp(p, it.s, it.tx, q.y - 3 * ease.outCubic(clamp(pu / 0.1)), { white: pu > 0.04, k: pu > 0.07 ? 0.75 : 1 });
        else {
          stamp(p, it.s, it.tx, q.y, { white: since < 0.05 });
          if (since < 0.3 || it.rare) halo(p, it.s, it.tx, q.y, since < 0.1 ? WHITE : it.hi, it.rare ? 1 : 1 - since / 0.3);
          // a glint crossing it now and then
          const u = (t * 0.7 + it.ph) % 1;
          if (u < 0.14) glint(p, it.tx - it.rad * 0.5 + it.rad * 2.4 * u, q.y - 5 + 20 * u, 2.6 * Math.sin((u / 0.14) * Math.PI), it.hi, 0.5);
        }
      }
      for (const r of rings) {
        const k = (t - r.t0) / 0.32, e = ease.outExpo(k);
        p.ring(r.x, r.y, r.r0 + (r.r - r.r0) * e, 1, k < 0.3 ? WHITE : r.hi, 1.2 - k);
        p.glowRing(r.x, r.y, r.r0 + (r.r - r.r0) * e, 4, r.c, 0.4 * (1 - k));
      }
      ps.draw(p, "front");
      lights.draw(p);
    },
  };
}
