export function DocumentNavigation({
  label,
  sections,
}: {
  label: string;
  sections: { id: string; title: string }[];
}) {
  return (
    <nav className="document-navigation" aria-label={label}>
      <span className="document-navigation-label">On this page</span>
      {sections.map((section) => (
        <button
          key={section.id}
          onClick={() => {
            const target = document.getElementById(section.id);
            if (target instanceof HTMLDetailsElement) target.open = true;
            target?.scrollIntoView({ block: "start", behavior: "smooth" });
          }}
        >
          {section.title}
        </button>
      ))}
    </nav>
  );
}
