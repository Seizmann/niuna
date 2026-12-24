"use client";

import Image from "next/image";
import { useEffect, useState } from "react";

import { ArrowIcon, CheckIcon, GithubIcon } from "@/components/icons";
import { GITHUB_APP_URL } from "@/lib/mock-data";

// Hero storyboard from the Figma design: glow/nav -> headline + PR window
// -> review comment posts -> warning + check complete, then loops.
// Mobile and reduced-motion users get the final state with a light fade.
export function Hero() {
  const [stage, setStage] = useState(0);

  useEffect(() => {
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const mobile = window.matchMedia("(max-width: 760px)").matches;
    if (reduced || mobile) {
      const timer = setTimeout(() => setStage(3), 0);
      return () => clearTimeout(timer);
    }
    let timer: ReturnType<typeof setTimeout>;
    const run = (next: number) => {
      setStage(next);
      timer = setTimeout(() => run(next >= 3 ? 1 : next + 1), next >= 3 ? 5200 : 1100);
    };
    timer = setTimeout(() => run(1), 250);
    return () => clearTimeout(timer);
  }, []);

  return (
    <>
      <div className={`hero-copy hero-stage${stage >= 1 ? " on" : ""}`}>
        <p className="beta-pill">
          <i aria-hidden="true" /> Now in beta — free for your first 2 repositories
        </p>
        <h1>
          An autonomous GitHub agent
          <br />
          <span className="grad">that reviews your changes.</span>
        </h1>
        <p className="lede">
          Niuna understands your codebase, reviews your changes, verifies your fixes, and takes
          action within the boundaries you define. It only comments — it never approves or
          requests changes.
        </p>
        <div className="hero-ctas">
          <a className="btn btn-primary" href={GITHUB_APP_URL}>
            <GithubIcon /> Install on GitHub — free
          </a>
          <a className="btn btn-ghost" href="#how-it-works">
            See how it works <ArrowIcon />
          </a>
        </div>
        <p className="microcopy">
          Free: 2 repositories · 50 reviews/month · No credit card · Code never stored
        </p>
      </div>

      <div className="wrap">
        <div className={`pr-window hero-stage${stage >= 1 ? " on" : ""}`} aria-label="Example Niuna pull request review">
          <div className="pr-head">
            <span className="dot" style={{ background: "#ff5f57" }} />
            <span className="dot" style={{ background: "#febc2e" }} />
            <span className="dot" style={{ background: "#28c840" }} />
            <span>acme/api · Pull request #128 · feat: add rate limiter</span>
            <span className="pr-open">Open</span>
          </div>
          <div className="pr-body">
            <div className={`pr-anim${stage >= 2 ? " on" : ""}`}>
              <div className="pr-bot">
                <Image src="/niuna-avatar.png" alt="" width={26} height={26} />
                <strong>rexio-niuna[bot]</strong>
                <span className="bot-chip">bot</span>
                <time>reviewed just now</time>
              </div>
              <h3>RexiO Niuna review</h3>
              <p className="pr-summary">
                0 critical · 1 warning · 2 suggestions. The limiter looks solid overall; one edge
                case can let bursts through when the window resets.
              </p>
            </div>
            <div className={`pr-anim${stage >= 3 ? " on" : ""}`}>
              <div className="warn-card">
                <span className="warn-tag">WARNING</span>
                <span className="warn-file">src/limiter.ts:42</span>
                <p>
                  Window reset uses local time; use a monotonic clock so NTP jumps cannot reopen
                  the burst window.
                </p>
              </div>
              <div className="check-bar">
                <CheckIcon size={16} /> RexiO Niuna check — completed
                <span className="mono">Reviewed commit a1b2c3d · plan: free</span>
              </div>
              <div className="cmd-chips">
                <span className="cmd-chip">@rexio-niuna explain</span>
                <span className="cmd-chip">@rexio-niuna summary</span>
                <span className="cmd-chip">@rexio-niuna review</span>
                <span className="cmd-note">Comment-only. Never approves.</span>
              </div>
            </div>
          </div>
        </div>

        <div className="stats">
          {[
            ["50", "Free reviews every month"],
            ["10", "Inline comments per review"],
            ["0", "Lines of your code stored"],
            ["2", "Languages — English + Bangla"],
          ].map(([num, label]) => (
            <div className="stat" key={label}>
              <b>{num}</b>
              <span>{label}</span>
            </div>
          ))}
        </div>
      </div>
    </>
  );
}
