import { createFileRoute } from "@tanstack/react-router";

import { AccountsPage } from "../kaw/Accounts";

export const Route = createFileRoute("/_chat/settings/accounts")({ component: AccountsPage });
