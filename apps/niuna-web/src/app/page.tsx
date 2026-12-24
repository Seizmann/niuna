import { site } from "@/lib/site";

// Placeholder home page for the repo foundation (roadmap step 1).
// The real landing page, dashboard, and docs arrive in roadmap step 8.
export default function HomePage() {
  return (
    <main>
      <h1>{site.name}</h1>
      <p>{site.description}</p>
      <p>Status: {site.status}.</p>
    </main>
  );
}
