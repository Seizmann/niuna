"use client";

import { useRef, useState } from "react";

/**
 * Custom demo player: a single centered play/pause button, no native
 * controls (no seek bar, volume, or fullscreen). Clicking anywhere on
 * the video toggles playback; while playing, the pause button appears
 * on hover/focus only.
 */
export function DemoVideo() {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [playing, setPlaying] = useState(false);

  function toggle() {
    const video = videoRef.current;
    if (!video) return;
    if (video.paused) {
      video.play().catch(() => {
        // Play can reject (e.g. interrupted by a quick pause tap, or the
        // source fails to load). The onPlay/onPause handlers keep `playing`
        // accurate; catch here so the rejection is never unhandled.
        setPlaying(false);
      });
    } else {
      video.pause();
    }
  }

  return (
    <div className={`demo-player${playing ? " playing" : ""}`} onClick={toggle}>
      <video
        ref={videoRef}
        className="demo-video"
        preload="none"
        playsInline
        poster="/niuna-agentic-poster.jpg"
        width={1920}
        height={1080}
        aria-label="Niuna product film: the verification layer between coding agents and your main branch — Niuna reviews a payment webhook pull request, fixes an idempotency bug, re-checks it, and merges only inside team-defined boundaries"
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onEnded={() => setPlaying(false)}
      >
        <source src="/niuna-agentic.mp4" type="video/mp4" />
        Your browser does not support embedded video.{" "}
        <a href="/niuna-agentic.mp4">Download the Niuna demo video</a>.
      </video>
      <button
        type="button"
        className="demo-player-btn"
        aria-label={playing ? "Pause video" : "Play video"}
      >
        {playing ? "❚❚" : "▶"}
      </button>
    </div>
  );
}
