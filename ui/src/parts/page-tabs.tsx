import type { ReactNode } from "react";
import "./page-tabs.css";

export function PageTabs<T extends string>({
  label,
  value,
  items,
  onChange,
  className = "",
}: {
  label: string;
  value: T;
  items: { value: T; label: ReactNode; id: string; panel: string }[];
  onChange: (value: T) => void;
  className?: string;
}) {
  return (
    <div className={"page-tabs " + className} role="tablist" aria-label={label}>
      {items.map((item, index) => (
        <button
          key={item.value}
          role="tab"
          id={item.id}
          aria-controls={item.panel}
          aria-selected={value === item.value}
          tabIndex={value === item.value ? 0 : -1}
          onClick={() => onChange(item.value)}
          onKeyDown={(event) => {
            const next =
              event.key === "ArrowRight"
                ? (index + 1) % items.length
                : event.key === "ArrowLeft"
                  ? (index + items.length - 1) % items.length
                  : event.key === "Home"
                    ? 0
                    : event.key === "End"
                      ? items.length - 1
                      : undefined;
            if (next === undefined) return;
            event.preventDefault();
            onChange(items[next].value);
            document.getElementById(items[next].id)?.focus();
          }}
        >
          {item.label}
        </button>
      ))}
    </div>
  );
}
