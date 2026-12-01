"use client";

import { Pause, Play } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import styles from "./cockpit-overview.module.css";

function playRotation(video: HTMLVideoElement) {
  if (!video.getAttribute("src")) video.src = "/figma/cockpit/earth-rotation.mp4";
  void video.play().catch(() => {
    // Keep the still image when the browser blocks autoplay or media is unavailable.
  });
}

export function CockpitEarth() {
  const videoRef = useRef<HTMLVideoElement>(null);
  const userPaused = useRef(false);
  const [playing, setPlaying] = useState(false);
  const [ready, setReady] = useState(false);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const video = videoRef.current;
    if (!video || typeof IntersectionObserver === "undefined") return;

    const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
    let visible = false;
    const syncPlayback = () => {
      if (visible && !document.hidden && !reducedMotion.matches && !userPaused.current && !video.error) {
        playRotation(video);
      } else {
        if (!video.paused) video.pause();
      }
    };

    const observer = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting;
      syncPlayback();
    });
    observer.observe(video);
    document.addEventListener("visibilitychange", syncPlayback);
    reducedMotion.addEventListener("change", syncPlayback);

    return () => {
      observer.disconnect();
      document.removeEventListener("visibilitychange", syncPlayback);
      reducedMotion.removeEventListener("change", syncPlayback);
      if (!video.paused) video.pause();
    };
  }, []);

  function toggleRotation() {
    const video = videoRef.current;
    if (!video) return;
    userPaused.current = !video.paused;
    if (userPaused.current) video.pause();
    else playRotation(video);
  }

  const label = playing ? "暂停地球旋转" : "播放地球旋转";
  return (
    <div className={styles.earth}>
      <video
        ref={videoRef}
        className={styles.earthVideo}
        aria-hidden="true"
        data-ready={ready && !failed}
        loop muted playsInline preload="none" disablePictureInPicture
        onLoadedData={() => setReady(true)}
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onError={() => setFailed(true)}
      />
      {failed ? null : (
        <button className={styles.earthToggle} type="button" onClick={toggleRotation} aria-label={label} title={label}>
          {playing ? <Pause size={14} aria-hidden="true" /> : <Play size={14} aria-hidden="true" />}
        </button>
      )}
    </div>
  );
}
