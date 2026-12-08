import { useId } from "react";
import { Picker } from "@kilantis/sienna/components/Picker";
import "./status-select.css";
export function StatusSelect({
  label,
  value,
  options,
  onChange,
  disabled = false,
  showLabel = false,
}: {
  label: string;
  value: string;
  options: { value: string; label: string; disabled?: boolean }[];
  onChange: (value: string) => void;
  disabled?: boolean;
  showLabel?: boolean;
}) {
  const id = useId();
  return (
    <div className="status-select">
      {showLabel && <label htmlFor={id}>{label}</label>}
      <Picker
        id={id}
        aria-label={label}
        value={value}
        options={options}
        disabled={disabled}
        onValueChange={onChange}
      />
    </div>
  );
}
