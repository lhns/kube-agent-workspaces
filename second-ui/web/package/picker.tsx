// Ours: where the model is chosen, the way to the accounts (A4), and no list of models while no
// account is signed in (A7).
import { useNavigate } from "@tanstack/react-router";
import { UserPlusIcon } from "lucide-react";
import { useCallback, type ReactNode } from "react";

import { Button } from "../components/ui/button";
import { api } from "./api";
import { useLoad } from "./ui";

export function useManageAccounts() {
  const navigate = useNavigate();
  return useCallback(() => void navigate({ to: "/settings/accounts" }), [navigate]);
}

// In place of upstream's "No provider available": if that is for lack of an account, one button.
export function NoAccount({ children }: { children: ReactNode }) {
  const accounts = useLoad(api.accounts, (data) => (data?.enabled && !data.accounts.length ? 3000 : false)).data;
  const manage = useManageAccounts();
  if (!accounts?.enabled || accounts.accounts.length) return children;
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      <span className="text-muted-foreground text-xs">No account is signed in.</span>
      <Button type="button" size="sm" onClick={manage}>
        <UserPlusIcon />
        Add account
      </Button>
    </div>
  );
}
