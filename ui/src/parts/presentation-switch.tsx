import "./presentation-switch.css";

/** Editor presentation, kept separate from navigation tabs and data filters. */
export function PresentationSwitch({
  label,
  yaml,
  onStandard,
  onYaml,
  standardDisabled = false,
  yamlDisabled = false,
}: {
  label: string;
  yaml: boolean;
  onStandard: () => void;
  onYaml: () => void;
  standardDisabled?: boolean;
  yamlDisabled?: boolean;
}) {
  return (
    <div className="editor-presentation" role="group" aria-label={label}>
      <button
        type="button"
        aria-pressed={!yaml}
        disabled={standardDisabled}
        onClick={onStandard}
      >
        Standard
      </button>
      <button
        type="button"
        aria-pressed={yaml}
        disabled={yamlDisabled}
        onClick={onYaml}
      >
        YAML
      </button>
    </div>
  );
}
