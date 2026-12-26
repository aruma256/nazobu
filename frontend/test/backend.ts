import {
  createClient,
  createRouterTransport,
  type ServiceImpl,
  type Transport,
} from "@connectrpc/connect";
import { beforeEach } from "vitest";

import { EventService } from "@/app/gen/nazobu/v1/event_pb";
import { MyPageService } from "@/app/gen/nazobu/v1/mypage_pb";
import { TicketService } from "@/app/gen/nazobu/v1/ticket_pb";
import { UserService } from "@/app/gen/nazobu/v1/user_pb";

type Backend = {
  user?: Partial<ServiceImpl<typeof UserService>>;
  myPage?: Partial<ServiceImpl<typeof MyPageService>>;
  event?: Partial<ServiceImpl<typeof EventService>>;
  ticket?: Partial<ServiceImpl<typeof TicketService>>;
};

let current: Transport;

export function serveBackend({ user = {}, myPage = {}, event = {}, ticket = {} }: Backend) {
  current = createRouterTransport(({ service }) => {
    service(UserService, user);
    service(MyPageService, myPage);
    service(EventService, event);
    service(TicketService, ticket);
  });
}

beforeEach(() => serveBackend({}));

const transport: Transport = {
  unary: (...args) => current.unary(...args),
  stream: (...args) => current.stream(...args),
};

export const userClient = createClient(UserService, transport);
export const myPageClient = createClient(MyPageService, transport);
export const eventClient = createClient(EventService, transport);
export const ticketClient = createClient(TicketService, transport);
