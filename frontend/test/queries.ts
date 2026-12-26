import { screen, within } from "@testing-library/react";

export function definitionOf(term: string, container: HTMLElement = document.body) {
  return within(container).getByText(term, { selector: "dt" }).nextElementSibling;
}

export function sectionOf(heading: string | RegExp) {
  const section = screen.getByRole("heading", { name: heading }).closest("section");
  if (section === null) throw new Error(`section が見つからない: ${heading}`);
  return section;
}
