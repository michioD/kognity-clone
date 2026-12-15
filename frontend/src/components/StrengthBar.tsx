export function StrengthBar({ masteryPct, label, compact = false }: {
  masteryPct: number; label?: string; compact?: boolean;
}) {
  const pct = Math.round(Math.max(0, Math.min(100, masteryPct)));
  return (
    <div className={compact ? "mastery compact" : "mastery"}>
      {label && <span>{label}</span>}
      <strong>{pct}%</strong>
      <div role="meter" aria-label={label || "Mastery"} aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}>
        <div style={{ width: pct + "%" }} />
      </div>
    </div>
  );
}
