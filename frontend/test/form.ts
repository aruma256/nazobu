import { screen } from "@testing-library/react";
import type { UserEvent } from "@testing-library/user-event";

export async function fillIn(user: UserEvent, values: Record<string, string>) {
  for (const [label, value] of Object.entries(values)) {
    const field = screen.getByLabelText(label);
    await user.clear(field);
    if (value !== "") await user.type(field, value);
  }
}
