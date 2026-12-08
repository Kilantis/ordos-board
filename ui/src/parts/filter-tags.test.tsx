import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { FilterTags } from "./filter-tags";
import type { FilterFieldOption, FilterTag } from "./filter-tags";

afterEach(cleanup);

const fields: FilterFieldOption[] = [
  { key: "search", label: "Search", default: true },
  {
    key: "status",
    label: "Status",
    options: [
      { value: "in-code", label: "In code" },
      { value: "parked", label: "Parked" },
    ],
  },
];

function type(value: string): void {
  fireEvent.change(screen.getByRole("combobox", { name: "Filter" }), {
    target: { value },
  });
}
function commit(): void {
  fireEvent.submit(
    screen.getByLabelText("Filter", { exact: true }).closest("form")!,
  );
}

test("a field:value entry commits as a removable tag", () => {
  const onChange = vi.fn();
  const { rerender } = render(
    <FilterTags fields={fields} tags={[]} onChange={onChange} />,
  );
  type("status:parked");
  commit();
  expect(onChange).toHaveBeenCalledWith([{ field: "status", value: "parked" }]);

  rerender(
    <FilterTags
      fields={fields}
      tags={[{ field: "status", value: "parked" }]}
      onChange={onChange}
    />,
  );
  expect(screen.getByText("Status: Parked")).toBeDefined();
  fireEvent.click(
    screen.getByRole("button", { name: "Remove filter Status:Parked" }),
  );
  expect(onChange).toHaveBeenLastCalledWith([]);
});

test("adding a tag for a field already present replaces it, keeping other fields", () => {
  const onChange = vi.fn();
  const tags: FilterTag[] = [
    { field: "search", value: "docker" },
    { field: "status", value: "parked" },
  ];
  render(<FilterTags fields={fields} tags={tags} onChange={onChange} />);
  type("status:in-code");
  commit();
  expect(onChange).toHaveBeenCalledWith([
    { field: "search", value: "docker" },
    { field: "status", value: "in-code" },
  ]);
});

test("a value that is not one of the field's known options is refused", () => {
  const onChange = vi.fn();
  render(<FilterTags fields={fields} tags={[]} onChange={onChange} />);
  type("status:archived");
  commit();
  expect(onChange).not.toHaveBeenCalled();
  expect(screen.getByRole("alert").textContent).toContain("archived");
});

test("an entry with no colon commits to the field marked default", () => {
  const onChange = vi.fn();
  render(<FilterTags fields={fields} tags={[]} onChange={onChange} />);
  type("docker runner");
  commit();
  expect(onChange).toHaveBeenCalledWith([
    { field: "search", value: "docker runner" },
  ]);
});

test("a value may itself contain a colon; only the first one separates field from value", () => {
  const onChange = vi.fn();
  render(<FilterTags fields={fields} tags={[]} onChange={onChange} />);
  type("search:ORD-42: the runner");
  commit();
  expect(onChange).toHaveBeenCalledWith([
    { field: "search", value: "ORD-42: the runner" },
  ]);
});
