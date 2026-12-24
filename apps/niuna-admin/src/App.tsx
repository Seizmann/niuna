import { adminStatus } from "./lib/status";

// Placeholder shell for the repo foundation (roadmap step 1).
// The real admin panel arrives in roadmap step 9.
export default function App() {
  return (
    <main>
      <h1>{adminStatus.title}</h1>
      <p>{adminStatus.message}</p>
    </main>
  );
}
