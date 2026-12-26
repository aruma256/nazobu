import { create, type MessageInitShape } from "@bufbuild/protobuf";

import { EventSchema } from "@/app/gen/nazobu/v1/event_pb";
import { TicketSchema } from "@/app/gen/nazobu/v1/ticket_pb";

export function buildTicket(overrides: MessageInitShape<typeof TicketSchema> = {}) {
  return create(TicketSchema, {
    id: "ticket-1",
    eventId: "event-1",
    eventTitle: "古城からの脱出",
    startAt: "2026-10-10T13:00:00+09:00",
    pricePerPerson: 4000,
    maxParticipants: 4,
    eventExpectedDurationMinutes: 120,
    purchaserName: "立花",
    ...overrides,
  });
}

export function buildEvent(overrides: MessageInitShape<typeof EventSchema> = {}) {
  return create(EventSchema, {
    id: "event-1",
    title: "古城からの脱出",
    url: "https://example.com/castle",
    expectedDurationMinutes: 120,
    ...overrides,
  });
}
