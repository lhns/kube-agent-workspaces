// In place of upstream's page of environments: here those are the sandboxes, which have a page.
import { createFileRoute, redirect } from "@tanstack/react-router";

export const Route = createFileRoute("/_chat/settings/connections")({
  beforeLoad: () => {
    throw redirect({ to: "/settings/sandboxes", replace: true });
  },
});
