import { ImageResponse } from "next/og";

export const alt = "RexiO Niuna — AI code review for GitHub pull requests";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

/** Branded 1200×630 social card, generated at build/request time. */
export default function OpenGraphImage() {
  return new ImageResponse(
    (
      <div
        style={{
          width: "100%",
          height: "100%",
          display: "flex",
          flexDirection: "column",
          justifyContent: "space-between",
          padding: "72px 80px",
          background: "#06100c",
          color: "#ffffff",
          fontFamily: "sans-serif",
        }}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 16, fontSize: 34, fontWeight: 600 }}>
          <div
            style={{
              width: 26,
              height: 26,
              borderRadius: 999,
              background: "#2ee6a8",
              display: "flex",
            }}
          />
          RexiO Niuna
        </div>
        <div style={{ display: "flex", flexDirection: "column", gap: 24 }}>
          <div style={{ fontSize: 76, fontWeight: 600, lineHeight: 1.08, letterSpacing: -2 }}>
            A second reviewer on every pull request.
          </div>
          <div style={{ fontSize: 32, lineHeight: 1.4, color: "#a9beb2", maxWidth: 920 }}>
            AI code review for GitHub — summary plus inline findings ranked by severity, in
            English or Bangla. Comment-only by default; your code is never stored.
          </div>
        </div>
        <div
          style={{
            display: "flex",
            justifyContent: "space-between",
            fontSize: 28,
            color: "#8fa89a",
          }}
        >
          <span>niuna.rexio.pro</span>
          <span>Free for 2 repositories · Pro $9/month</span>
        </div>
      </div>
    ),
    size,
  );
}
