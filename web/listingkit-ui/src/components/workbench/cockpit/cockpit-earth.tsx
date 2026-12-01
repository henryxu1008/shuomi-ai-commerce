"use client";

import { useEffect, useRef, useState } from "react";
import styles from "./cockpit-overview.module.css";

export function CockpitEarth() {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [showVideo, setShowVideo] = useState(false);

  useEffect(() => {
    const video = videoRef.current;
    if (!video || typeof IntersectionObserver === "undefined") return;

    const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
    let visible = false;
    const syncPlayback = () => {
      if (visible && !document.hidden && !reducedMotion.matches && !video.error) {
        if (!video.hasAttribute("src")) video.src = "/figma/cockpit/earth-rotation.mp4";
        void video.play().catch(() => {
          // Keep the still image when the browser blocks autoplay or media is unavailable.
        });
      } else if (!video.paused) {
        video.pause();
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

  return (
    <div className={styles.earth} aria-hidden="true">
      <video
        ref={videoRef}
        className={styles.earthVideo}
        data-ready={showVideo}
        loop muted playsInline preload="none" disablePictureInPicture
        onLoadedData={() => setShowVideo(true)}
        onError={() => setShowVideo(false)}
      />
    </div>
  );
}
