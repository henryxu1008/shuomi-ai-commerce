"use client";

import { useEffect, useRef, useState } from "react";
import { createEarthRenderer } from "./cockpit-earth-renderer";
import styles from "./cockpit-overview.module.css";

const TURN_MS = 90_000;
const START_LONGITUDE = 22 / 360;

export function CockpitEarth() {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || typeof IntersectionObserver === "undefined" || typeof ResizeObserver === "undefined") return;

    const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
    const surface = new Image();
    let renderer: ReturnType<typeof createEarthRenderer> = null;
    let loaded = false;
    let visible = false;
    let unavailable = false;
    let frame = 0;
    let elapsed = 0;
    let lastTime: number | undefined;

    const resize = () => {
      if (!renderer) return;
      const pixels = Math.round(canvas.clientWidth * Math.min(window.devicePixelRatio, 2));
      renderer.resize(Math.max(1, Math.min(384, pixels)));
    };

    const stop = () => {
      cancelAnimationFrame(frame);
      frame = 0;
      lastTime = undefined;
    };

    const draw = (time: number) => {
      if (!renderer) return;
      if (lastTime !== undefined) elapsed = (elapsed + time - lastTime) % TURN_MS;
      else resize();
      lastTime = time;
      renderer.draw(START_LONGITUDE - elapsed / TURN_MS);
      frame = requestAnimationFrame(draw);
    };

    const sync = () => {
      if (!visible || document.hidden || reducedMotion.matches || unavailable) {
        stop();
        return;
      }
      if (!surface.hasAttribute("src")) surface.src = "/figma/cockpit/earth-surface.webp";
      if (!loaded || frame) return;
      if (!renderer) {
        renderer = createEarthRenderer(canvas, surface);
        if (!renderer) {
          unavailable = true;
          return;
        }
        resize();
        renderer.draw(START_LONGITUDE - elapsed / TURN_MS);
        setReady(true);
      }
      frame = requestAnimationFrame(draw);
    };

    surface.onload = () => { loaded = true; sync(); };
    const visibility = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting;
      sync();
    });
    visibility.observe(canvas.parentElement ?? canvas);
    const sizing = new ResizeObserver(resize);
    sizing.observe(canvas);

    const contextLost = (event: Event) => {
      event.preventDefault();
      unavailable = true;
      renderer = null;
      stop();
      setReady(false);
    };
    const contextRestored = () => { unavailable = false; sync(); };
    canvas.addEventListener("webglcontextlost", contextLost);
    canvas.addEventListener("webglcontextrestored", contextRestored);
    document.addEventListener("visibilitychange", sync);
    reducedMotion.addEventListener("change", sync);

    return () => {
      stop();
      surface.onload = null;
      visibility.disconnect();
      sizing.disconnect();
      canvas.removeEventListener("webglcontextlost", contextLost);
      canvas.removeEventListener("webglcontextrestored", contextRestored);
      document.removeEventListener("visibilitychange", sync);
      reducedMotion.removeEventListener("change", sync);
      renderer?.dispose();
    };
  }, []);

  return (
    <div className={styles.earth} aria-hidden="true" data-ready={ready}>
      <canvas ref={canvasRef} className={styles.earthCanvas} width={192} height={192} />
    </div>
  );
}
