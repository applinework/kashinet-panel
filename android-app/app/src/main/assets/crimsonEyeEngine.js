window.mountCrimsonEye = function mountCrimsonEye(canvas) {
  'use strict';
  if (!canvas) return () => {};

  const RAMP = ' .:-=+*%#@';
  const RAMP_LEN = RAMP.length;
  const GLITCH_CHARS = '01#$%&*@?/|\\<>+=';
  const GLITCH_LEN = GLITCH_CHARS.length;
  const TEAR_CHARS = '|:.o0';

  const clamp = (v, lo, hi) => (v < lo ? lo : v > hi ? hi : v);
  const smoothstep = (x) => {
    const t = clamp(x, 0, 1);
    return t * t * (3 - 2 * t);
  };
  const bump = (t, center, width) => {
    const d = (t - center) / width;
    return Math.exp(-d * d);
  };
  const hash2 = (x, y) => {
    const s = Math.sin(x * 127.1 + y * 311.7) * 43758.5453123;
    return s - Math.floor(s);
  };

  const ctx = canvas.getContext('2d', { alpha: false });
  if (!ctx) return () => {};

  const state = {
    width: 0,
    height: 0,
    dpr: 1,
    cols: 0,
    rows: 0,
    cellW: 10,
    cellH: 16,
    fontSize: 14,
    fontSpec: '700 14px monospace',

    startTime: performance.now(),
    t: 0,

    // Gaze & pointer
    autoDemo: false,
    pointerActive: false,
    lastPointerMove: -10,
    targetX: 0,
    targetY: 0,
    gazeX: 0,
    gazeY: 0,
    saccadeX: 0,
    saccadeY: 0,
    nextSaccade: 1.5,

    // Eyelids & reactions
    slitMode: false,
    slitAmount: 0,
    nextBlink: 3.4,
    blinkStart: -10,
    flinchStart: -10,
    pokeCount: 0,

    // Glitch
    glitchStrength: 0,
    glitchBurstEnd: 0,
    nextAutoGlitch: 11.5,

    // Blood tears
    tears: [],
    nextAutoTear: 4.8,

    // Precomputed veins & background field
    veins: [],
    bgField: null,

    // Reusable grid buffers
    charIdx: null,
    colR: null,
    colG: null,
    colB: null,
    rowShift: null,
  };

  function generateVeins() {
    const veins = [];
    const numRoots = 22;
    for (let i = 0; i < numRoots; i++) {
      const baseAngle = (i / numRoots) * Math.PI * 2 + (hash2(i, 1.3) - 0.5) * 0.25;
      const segments = [];
      let r = 0.52;
      let a = baseAngle;
      for (let s = 0; s < 16; s++) {
        const x1 = Math.cos(a) * r;
        const y1 = Math.sin(a) * r * 0.85;
        r += 0.09 + hash2(i, s * 3.1) * 0.055;
        a += (hash2(i * 2.7, s) - 0.5) * 0.32;
        const x2 = Math.cos(a) * r;
        const y2 = Math.sin(a) * r * 0.85;
        segments.push({ x1, y1, x2, y2, w: 0.018 * (1 - s / 20) });

        if (s === 4 || s === 9) {
          const fa = a + (hash2(s, i) > 0.5 ? 0.35 : -0.35);
          segments.push({
            x1: x2,
            y1: y2,
            x2: x2 + Math.cos(fa) * 0.17,
            y2: y2 + Math.sin(fa) * 0.15,
            w: 0.011,
          });
        }
      }
      veins.push(segments);
    }
    state.veins = veins;
  }

  function distToSegmentSq(px, py, x1, y1, x2, y2) {
    const dx = x2 - x1;
    const dy = y2 - y1;
    const lenSq = dx * dx + dy * dy || 1e-6;
    const t = clamp(((px - x1) * dx + (py - y1) * dy) / lenSq, 0, 1);
    const nx = x1 + t * dx;
    const ny = y1 + t * dy;
    const ex = px - nx;
    const ey = py - ny;
    return ex * ex + ey * ey;
  }

  function rebuildGrid() {
    state.width = Math.max(320, window.innerWidth);
    state.height = Math.max(200, window.innerHeight);
    state.dpr = Math.min(window.devicePixelRatio || 1, 2);

    canvas.width = Math.floor(state.width * state.dpr);
    canvas.height = Math.floor(state.height * state.dpr);
    ctx.setTransform(state.dpr, 0, 0, state.dpr, 0, 0);

    // Scale character density cleanly to full desktop monitors while staying smooth
    const scale = clamp(Math.min(state.width, state.height) / 720, 0.85, 1.35);
    state.cellW = Math.round(9.5 * scale);
    state.cellH = Math.round(16 * scale);
    state.fontSize = Math.round(14 * scale);
    state.fontSpec = `700 ${state.fontSize}px ${getComputedStyle(document.body).fontFamily}`;

    state.cols = Math.ceil(state.width / state.cellW);
    state.rows = Math.ceil(state.height / state.cellH);

    const total = state.cols * state.rows;
    state.charIdx = new Int16Array(total);
    state.colR = new Uint8Array(total);
    state.colG = new Uint8Array(total);
    state.colB = new Uint8Array(total);
    state.rowShift = new Int16Array(state.rows);
    state.bgField = new Float32Array(total);

    const eyeRx = Math.min(state.width * 0.36, state.height * 0.62);
    const eyeRy = eyeRx * 0.55;
    const cx = state.width * 0.5;
    const cy = state.height * 0.5;

    for (let r = 0; r < state.rows; r++) {
      const py = (r + 0.5) * state.cellH;
      const ny = (py - cy) / eyeRy;
      for (let c = 0; c < state.cols; c++) {
        const px = (c + 0.5) * state.cellW;
        const nx = (px - cx) / eyeRx;

        let veinVal = 0;
        const radial = Math.hypot(nx, ny * 0.8);
        if (radial > 0.45 && radial < 2.6) {
          for (let v = 0; v < state.veins.length; v++) {
            const segs = state.veins[v];
            for (let s = 0; s < segs.length; s++) {
              const seg = segs[s];
              const d2 = distToSegmentSq(nx, ny * 0.8, seg.x1, seg.y1, seg.x2, seg.y2);
              const hit = Math.exp(-d2 / (seg.w * seg.w * 2.2));
              if (hit > veinVal) veinVal = hit;
            }
          }
        }

        const grain = 0.08 + 0.14 * hash2(c * 1.13, r * 1.71);
        const aura = Math.exp(-radial * radial * 0.45) * 0.2;
        state.bgField[r * state.cols + c] = clamp(grain + aura + veinVal * 0.55, 0, 1);
      }
    }
  }

  function spawnTear(normX = null) {
    const x = normX !== null ? clamp(normX, -0.65, 0.65) : (Math.random() - 0.5) * 0.9;
    state.tears.push({
      nx: x,
      bornAt: state.t,
      speed: 0.18 + Math.random() * 0.14,
      maxLen: 0.55 + Math.random() * 0.55,
      thickness: Math.random() > 0.6 ? 1 : 0,
    });
    if (state.tears.length > 8) {
      state.tears.shift();
    }
  }

  function triggerGlitch(duration = 1.15) {
    state.glitchBurstEnd = Math.max(state.glitchBurstEnd, state.t + duration);
  }

  function pokeEye(clientX) {
    state.flinchStart = state.t;
    state.pokeCount++;
    const nx = (clientX / state.width - 0.5) * 2;
    spawnTear(clamp(nx * 0.7, -0.6, 0.6));
    if (state.pokeCount % 3 === 0) {
      triggerGlitch(0.85);
    }
  }

  function computeLidOpen(t) {
    let open = Math.pow(smoothstep((t - 0.15) / 1.15), 0.75);

    if (t > state.nextBlink) {
      state.blinkStart = t;
      state.nextBlink = t + 3.2 + Math.random() * 3.8;
    }
    open *= 1 - 0.96 * bump(t, state.blinkStart + 0.09, 0.065);
    open *= 1 - 0.78 * bump(t, state.flinchStart + 0.06, 0.055);

    const distCenter = Math.hypot(state.gazeX, state.gazeY);
    const nearSquint = (1 - smoothstep(distCenter / 0.35)) * 0.14;
    open *= 1 - nearSquint;

    return clamp(open, 0, 1.05);
  }

  function updateKinematics(t, dt) {
    const idleFor = t - state.lastPointerMove;
    const useAuto = state.autoDemo || !state.pointerActive || idleFor > 5.0;

    if (useAuto) {
      if (t > state.nextSaccade) {
        const angle = Math.random() * Math.PI * 2;
        const radius = 0.25 + Math.random() * 0.65;
        state.saccadeX = Math.cos(angle) * radius;
        state.saccadeY = Math.sin(angle) * radius * 0.65;
        state.nextSaccade = t + 1.1 + Math.random() * 1.9;
      }
      state.targetX = state.saccadeX + Math.sin(t * 1.3) * 0.08;
      state.targetY = state.saccadeY + Math.cos(t * 0.9) * 0.06;
    }

    const followSpeed = 1 - Math.exp(-dt * 9.5);
    state.gazeX += (state.targetX - state.gazeX) * followSpeed;
    state.gazeY += (state.targetY - state.gazeY) * followSpeed;

    const targetSlit = state.slitMode ? 1 : 0;
    state.slitAmount += (targetSlit - state.slitAmount) * (1 - Math.exp(-dt * 8));

    if (t > state.nextAutoTear) {
      if (state.tears.length < 3) {
        spawnTear();
      }
      state.nextAutoTear = t + 5.5 + Math.random() * 4.5;
    }

    if (t > state.nextAutoGlitch) {
      triggerGlitch(1.25);
      state.nextAutoGlitch = t + 12.5 + Math.random() * 4.5;
    }

    const inBurst = t < state.glitchBurstEnd;
    const targetGlitch = inBurst ? 0.55 + 0.45 * Math.abs(Math.sin(t * 28.0)) : 0;
    state.glitchStrength += (targetGlitch - state.glitchStrength) * (1 - Math.exp(-dt * 18));
  }

  function renderFrame() {
    const { cols, rows, cellW, cellH, width, height, t } = state;
    const open = computeLidOpen(t);

    const cx = width * 0.5;
    const cy = height * 0.5;
    const eyeRx = Math.min(width * 0.36, height * 0.62);
    const eyeRy = eyeRx * 0.55;
    const sphereR = eyeRx * 0.72;

    const microX = Math.sin(t * 17.3) * 0.008 + Math.sin(t * 3.1) * 0.012;
    const microY = Math.cos(t * 13.7) * 0.006;
    const yaw = clamp(state.gazeX * 0.68 + microX, -0.78, 0.78);
    const pitch = clamp(state.gazeY * 0.48 + microY, -0.55, 0.55);

    const cosY = Math.cos(yaw);
    const sinY = Math.sin(yaw);
    const cosP = Math.cos(pitch);
    const sinP = Math.sin(pitch);

    const dist = Math.hypot(state.gazeX, state.gazeY);
    const flinchPulse = bump(t, state.flinchStart + 0.12, 0.25);
    const pupilR = clamp(0.17 + (1 - clamp(dist, 0, 1)) * 0.05 - flinchPulse * 0.06, 0.09, 0.24);
    const irisR = 0.58;

    const flicker = 0.96 + 0.04 * Math.sin(t * 23.0);

    const g = state.glitchStrength;
    for (let r = 0; r < rows; r++) {
      if (g > 0.04) {
        const band = Math.floor(r / 3);
        const h = hash2(band, Math.floor(t * 24));
        state.rowShift[r] = h > 1 - g * 0.55 ? Math.round((hash2(r, Math.floor(t * 30)) - 0.5) * 18 * g) : 0;
      } else {
        state.rowShift[r] = 0;
      }
    }

    ctx.fillStyle = '#000000';
    ctx.fillRect(0, 0, width, height);

    ctx.font = state.fontSpec;
    ctx.textBaseline = 'middle';
    ctx.textAlign = 'center';

    // Pass 1: 3D Eyeball, Eyelids & Subsurface Veins
    for (let r = 0; r < rows; r++) {
      const py = (r + 0.5) * cellH;
      const dy = py - cy;

      for (let c = 0; c < cols; c++) {
        const idx = r * cols + c;
        const px = (c + 0.5) * cellW;
        const dx = px - cx;

        const xr = clamp(dx / eyeRx, -1, 1);
        const almondShape = Math.pow(Math.max(0, 1 - xr * xr), 0.85);
        const upY = cy - eyeRy * almondShape * (0.06 + 0.94 * open);
        const loY = cy + eyeRy * almondShape * (0.1 + 0.9 * open);
        const insideEye = Math.abs(dx) < eyeRx && py > upY && py < loY && open > 0.02;

        let lum = 0;
        let cr = 0;
        let cg = 0;
        let cb = 0;

        if (insideEye) {
          const sx = dx / sphereR;
          const sy = dy / sphereR;
          const r2 = sx * sx + sy * sy;
          const sz = r2 < 1 ? Math.sqrt(1 - r2) : 0.05;

          const rx1 = sx * cosY - sz * sinY;
          const rz1 = sx * sinY + sz * cosY;
          const ry2 = sy * cosP - rz1 * sinP;
          const rz2 = sy * sinP + rz1 * cosP;

          const theta = Math.acos(clamp(rz2, -1, 1));
          const phi = Math.atan2(ry2, rx1);

          const lidShadow = 1 - 0.72 * Math.pow(clamp(1 - (py - upY) / (eyeRy * 0.45), 0, 1), 1.8);
          const botShadow = 1 - 0.35 * Math.pow(clamp(1 - (loY - py) / (eyeRy * 0.35), 0, 1), 1.6);
          const sphereShade = (0.35 + 0.65 * Math.pow(clamp(sz, 0, 1), 0.65)) * lidShadow * botShadow;

          const slitDist = Math.hypot(rx1 * (1 + state.slitAmount * 3.4), ry2 * (1 - state.slitAmount * 0.32));
          const inPupil = rz2 > 0 && slitDist < pupilR;
          const inIris = rz2 > 0 && theta < irisR;

          if (inPupil) {
            const edge = smoothstep(slitDist / pupilR);
            lum = 0.06 + 0.14 * edge * edge;
            cr = Math.round(90 * lum);
            cg = Math.round(12 * lum);
            cb = Math.round(18 * lum);
          } else if (inIris) {
            const irNorm = clamp((theta - pupilR * 0.72) / (irisR - pupilR * 0.72), 0, 1);
            const fibers =
              0.72 +
              0.22 * Math.sin(phi * 28 + Math.sin(irNorm * 9) * 1.5) +
              0.14 * Math.sin(phi * 53 - irNorm * 14);
            const limbalRing = 1 - 0.62 * Math.pow(smoothstep((irNorm - 0.76) / 0.24), 1.5);
            const coronaGlow = 0.58 + 0.42 * Math.exp(-Math.pow((irNorm - 0.36) / 0.38, 2));

            const irisLum = clamp(fibers * coronaGlow * limbalRing * (0.45 + 0.55 * sphereShade) * 1.28, 0.22, 1);
            lum = irisLum;
            cr = Math.round(clamp(255 * (0.58 + 0.42 * irisLum), 0, 255));
            cg = Math.round(clamp(26 * irisLum * irisLum, 0, 255));
            cb = Math.round(clamp(34 * irisLum * irisLum, 0, 255));
          } else {
            const edgeProx = clamp((Math.abs(dx) / eyeRx - 0.38) / 0.62, 0, 1);
            const scleraVein =
              edgeProx *
              Math.pow(Math.max(0, Math.sin(phi * 11 + theta * 7 + Math.sin(dx * 0.05) * 2)), 4);
            const grain = 0.88 + 0.12 * hash2(c, r);
            const scleraLum = clamp(0.86 * sphereShade * grain, 0.08, 1);

            lum = scleraLum;
            const redTint = clamp(scleraVein * 0.85 + edgeProx * 0.22, 0, 0.85);
            cr = Math.round(clamp(235 * scleraLum + 20 * redTint, 0, 255));
            cg = Math.round(clamp(228 * scleraLum * (1 - redTint * 0.85), 0, 255));
            cb = Math.round(clamp(225 * scleraLum * (1 - redTint * 0.88), 0, 255));
          }

          // Specular catchlight
          const specX = dx + eyeRx * 0.22;
          const specY = dy + eyeRy * 0.26;
          const spec = Math.exp(-(specX * specX + specY * specY) / (eyeRx * eyeRx * 0.014));
          if (spec > 0.22) {
            const sAmt = clamp((spec - 0.22) * 1.4, 0, 1) * lidShadow;
            lum = Math.max(lum, 0.95 * sAmt);
            cr = Math.round(cr + (255 - cr) * sAmt);
            cg = Math.round(cg + (255 - cg) * sAmt);
            cb = Math.round(cb + (255 - cb) * sAmt);
          }

          // Eyelid rim
          const distLid = Math.min(Math.abs(py - upY), Math.abs(py - loY));
          if (distLid < cellH * 0.85) {
            const rim = 1 - distLid / (cellH * 0.85);
            cr = Math.round(cr * (1 - rim * 0.35) + 140 * rim * 0.35);
            cg = Math.round(cg * (1 - rim * 0.6));
            cb = Math.round(cb * (1 - rim * 0.6));
          }
        } else {
          const bg = state.bgField[idx];
          const pulse = 0.78 + 0.22 * Math.sin(t * 2.1 + r * 0.09);
          const fade = open > 0.02 ? 1 : smoothstep(t / 0.8);
          lum = bg * pulse * fade * 0.58;
          cr = Math.round(clamp(165 * lum + 24 * bg * bg, 0, 255));
          cg = Math.round(clamp(18 * lum, 0, 255));
          cb = Math.round(clamp(24 * lum, 0, 255));
        }

        lum *= flicker;

        state.charIdx[idx] = clamp(Math.floor(lum * (RAMP_LEN - 1) + 0.5), 0, RAMP_LEN - 1);
        state.colR[idx] = cr;
        state.colG[idx] = cg;
        state.colB[idx] = cb;
      }
    }

    // Pass 2: Dripping Crimson Blood Tears
    for (let i = 0; i < state.tears.length; i++) {
      const tear = state.tears[i];
      const age = t - tear.bornAt;
      if (age < 0) continue;

      const tx = cx + tear.nx * eyeRx;
      const xr = clamp(tear.nx, -1, 1);
      const almondShape = Math.pow(Math.max(0, 1 - xr * xr), 0.85);
      const startY = cy + eyeRy * almondShape * (0.1 + 0.9 * open);

      const tearCol = Math.floor(tx / cellW);
      const startRow = Math.floor(startY / cellH);
      const lenPx = Math.min(age * tear.speed * height, tear.maxLen * height);
      const lenRows = Math.max(1, Math.floor(lenPx / cellH));

      for (let j = 0; j < lenRows; j++) {
        const rr = startRow + j;
        if (rr < 0 || rr >= rows) continue;
        const isTip = j >= lenRows - 2;
        const fadeTail = 0.45 + 0.55 * (j / lenRows);

        for (let dc = -tear.thickness; dc <= tear.thickness; dc++) {
          if (!isTip && dc !== 0) continue;
          const cc = tearCol + dc;
          if (cc < 0 || cc >= cols) continue;
          const idx = rr * cols + cc;
          state.charIdx[idx] = isTip ? -4 : -1;
          state.colR[idx] = Math.round(clamp((isTip ? 255 : 210) * fadeTail, 0, 255));
          state.colG[idx] = isTip ? 28 : 10;
          state.colB[idx] = isTip ? 38 : 16;
        }
      }
    }

    // Pass 3: Render ASCII Grid + Chromatic Glitch Split
    const splitPx = g > 0.06 ? Math.round(3 + 11 * g) : 0;
    const tTick = Math.floor(t * 28);
    const cyanStyle = splitPx > 0 ? `rgba(0,245,255,${(0.38 * g).toFixed(2)})` : '';
    const redStyle = splitPx > 0 ? `rgba(255,20,40,${(0.55 * g).toFixed(2)})` : '';
    let lastFill = '';

    for (let r = 0; r < rows; r++) {
      const shift = state.rowShift[r];
      const py = (r + 0.5) * cellH;
      const rowHasGlitch = g > 0.08 && (shift !== 0 || hash2(r, tTick) > 1 - g * 0.25);

      for (let c = 0; c < cols; c++) {
        const srcCol = ((c - shift) % cols + cols) % cols;
        const idx = r * cols + srcCol;
        const ci = state.charIdx[idx];
        if (ci === 0) continue;

        const cr = state.colR[idx];
        const cg = state.colG[idx];
        const cb = state.colB[idx];
        if (cr + cg + cb < 18) continue;

        let ch;
        if (ci < 0) {
          ch = TEAR_CHARS[Math.min(TEAR_CHARS.length - 1, -ci - 1)];
        } else if (rowHasGlitch && hash2(c * 1.7 + tTick, r) > 0.72) {
          ch = GLITCH_CHARS[(c * 13 + r * 7 + tTick) % GLITCH_LEN];
        } else {
          ch = RAMP[ci];
        }

        const px = (c + 0.5) * cellW;

        if (splitPx > 0 && (rowHasGlitch || cr > 150)) {
          ctx.fillStyle = cyanStyle;
          ctx.fillText(ch, px + splitPx, py);
          ctx.fillStyle = redStyle;
          ctx.fillText(ch, px - splitPx, py);
          lastFill = redStyle;
        }

        const fill = `rgb(${cr & 248},${cg & 248},${cb & 248})`;
        if (fill !== lastFill) {
          ctx.fillStyle = fill;
          lastFill = fill;
        }
        ctx.fillText(ch, px, py);
      }
    }
  }

  function handlePointerMove(clientX, clientY) {
    state.targetX = clamp((clientX / state.width - 0.5) * 2, -1.15, 1.15);
    state.targetY = clamp((clientY / state.height - 0.5) * 2, -1.15, 1.15);
    state.pointerActive = true;
    state.lastPointerMove = state.t;
  }

  function toggleBrowserFullscreen() {
    if (!document.fullscreenElement) {
      document.documentElement.requestFullscreen?.().catch(() => {});
    } else {
      document.exitFullscreen?.().catch(() => {});
    }
  }

  let rafId = 0;
  let disposed = false;

  const onMouseMove = (e) => handlePointerMove(e.clientX, e.clientY);
  const onMouseDown = (e) => pokeEye(e.clientX);
  const onTouchMove = (e) => {
    if (e.touches.length > 0) handlePointerMove(e.touches[0].clientX, e.touches[0].clientY);
  };
  const onTouchStart = (e) => {
    if (e.touches.length > 0) {
      handlePointerMove(e.touches[0].clientX, e.touches[0].clientY);
      pokeEye(e.touches[0].clientX);
    }
  };
  const onResize = () => rebuildGrid();

  window.addEventListener('mousemove', onMouseMove);
  canvas.addEventListener('mousedown', onMouseDown);
  canvas.addEventListener('touchmove', onTouchMove, { passive: true });
  canvas.addEventListener('touchstart', onTouchStart, { passive: true });
  window.addEventListener('resize', onResize);

  let prevNow = performance.now();
  function tick(now) {
    if (disposed) return;
    const dt = Math.min(0.05, (now - prevNow) / 1000);
    prevNow = now;
    state.t = (now - state.startTime) / 1000;

    updateKinematics(state.t, dt);
    renderFrame();

    rafId = requestAnimationFrame(tick);
  }

  generateVeins();
  rebuildGrid();
  rafId = requestAnimationFrame(tick);

  return () => {
    disposed = true;
    cancelAnimationFrame(rafId);
    window.removeEventListener('mousemove', onMouseMove);
    canvas.removeEventListener('mousedown', onMouseDown);
    canvas.removeEventListener('touchmove', onTouchMove);
    canvas.removeEventListener('touchstart', onTouchStart);
    window.removeEventListener('resize', onResize);
  };
}
