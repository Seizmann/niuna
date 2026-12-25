/**
 * Niuna wordmark (owner-chosen W4): Fraunces serif "Niuna" with an
 * emerald period. The product name in copy and titles stays
 * "RexiO Niuna"; only the visual lockup drops the prefix.
 */
export function Wordmark() {
  return (
    <span className="wordmark" aria-hidden="true">
      Niuna<span className="wordmark-dot">.</span>
    </span>
  );
}
