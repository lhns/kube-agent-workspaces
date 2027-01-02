import { createFileRoute } from "@tanstack/react-router";

import { SetupPage } from "../kaw/Setup";

export const Route = createFileRoute("/_chat/settings/setup")({ component: SetupPage });
