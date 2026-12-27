import { createFileRoute } from "@tanstack/react-router";

import { SandboxesPage } from "../kaw/Sandboxes";

export const Route = createFileRoute("/_chat/settings/sandboxes")({ component: SandboxesPage });
