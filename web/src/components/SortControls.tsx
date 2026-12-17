import { defaultOrder, orderLabel, SORT_FIELDS, type Sort, type SortField } from "../sort";

interface Props {
  value: Sort;
  onChange: (next: Sort) => void;
}

/** Choose what to sort by, and flip the direction with the button beside it. */
export default function SortControls({ value, onChange }: Props) {
  const label = orderLabel(value.field, value.order);
  return (
    <div className="flex items-stretch gap-2">
      <select
        className="field w-auto"
        aria-label="Sort by"
        value={value.field}
        // Switching field starts from that field's natural direction (A–Z, newest, highest).
        onChange={(e) => {
          const field = e.target.value as SortField;
          onChange({ field, order: defaultOrder(field) });
        }}
      >
        {SORT_FIELDS.map((f) => (
          <option key={f.value} value={f.value}>
            {f.label}
          </option>
        ))}
      </select>
      <button
        type="button"
        className="btn-ghost self-stretch whitespace-nowrap border border-slate-300 dark:border-slate-700"
        title="Reverse the order"
        aria-label={`Order: ${label}. Reverse the order`}
        onClick={() => onChange({ field: value.field, order: value.order === "asc" ? "desc" : "asc" })}
      >
        <span aria-hidden>{value.order === "asc" ? "↑" : "↓"}</span>
        {label}
      </button>
    </div>
  );
}
