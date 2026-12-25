// The model picker of a sandbox by account. Our Paseo mounts this once for each sandbox reached
// through this server (patches/paseo/0013), apart from any chat; it draws the dialogs the picker
// asks for.
import type { PluginHostProps, PluginOpenScreenInput } from "@getpaseo/plugin/client";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../data";
import { folder } from "../model";
import { store } from "../open";
import { SignInDialog } from "../signin/dialog";
import { accounts as signIns } from "../signin/signin";
import { AddAccountDialog } from "./add";
import { useAccounts } from "./data";
import { addableAgents, OWN, pendingSignIn, placeOfModel, type Place } from "./model";

// What Paseo's patch passes, which the plugin SDK's types don't have.
export interface PickerAccounts {
  of(providerId: string, modelId: string | null): (Omit<Place, "account"> & { account: Place["account"] & { action?: { label: string; run(): void } } }) | null;
  add: { label: string; agentIds: readonly string[]; run(agentId: string): void };
  manage: { label: string; run(): void };
  text: { agent: string; account: string; switching: string };
}

export type PickerProps = PluginHostProps & {
  onAccounts(accounts: PickerAccounts | null): void;
  openScreen(input: PluginOpenScreenInput): void;
};

export function ModelAccounts({ theme, host, layout, onAccounts, openScreen }: PickerProps) {
  const web = layout.platform === "web";
  const sandboxes = useQuery({ queryKey: ["sandboxes"], queryFn: api.workspaces, enabled: web, retry: false });
  // Only the user's sandboxes, which the user API lists.
  const sandbox = sandboxes.data?.find((w) => w.serverID === host.id);
  const found = useAccounts(Boolean(sandbox));
  const data = sandbox && found.data?.enabled ? found.data : null;
  // Also open for a sign-in that was under way when the page went.
  const [adding, setAdding] = useState<string | null>(() => (pendingSignIn(store(), host.id) ? "" : null));
  const [signingIn, setSigningIn] = useState<(typeof signIns)[number] | null>(null);
  // A sandbox made after the list was read.
  const unknown = web && sandboxes.data !== undefined && !sandbox;
  useEffect(() => {
    if (unknown) void sandboxes.refetch();
  }, [unknown]);

  useEffect(() => {
    if (!data) return onAccounts(null);
    onAccounts({
      of(providerId, modelId) {
        const place = placeOfModel(data.accounts, providerId, modelId);
        // Claude Code and Codex can sign in inside the sandbox, whose login stays there.
        const signIn = place?.account.id === OWN.id && signIns.find((s) => s.id === place.agent.id);
        return place && signIn ? { ...place, account: { ...place.account, action: { label: "Sign in here", run: () => setSigningIn(signIn) } } } : place;
      },
      add: { label: "+ Add account", agentIds: addableAgents(data.providers), run: setAdding },
      manage: { label: "Manage accounts", run: () => openScreen({ screenId: "accounts" }) },
      text: { agent: "Agent", account: "Account", switching: "It gets only part of this chat's history." },
    });
  }, [data, onAccounts, openScreen]);

  if (!sandbox) return null;
  return (
    <>
      {adding !== null && data ? <AddAccountDialog theme={theme} accounts={data} agent={adding} sandbox={sandbox} at={host.id} onClose={() => setAdding(null)} /> : null}
      {signingIn ? (
        <SignInDialog
          key={signingIn.id}
          theme={theme}
          serverId={host.id}
          directory={folder(sandbox)}
          name={sandbox.name}
          account={signingIn}
          costs={Boolean(sandbox.cost)}
          onDone={() => setSigningIn(null)}
          onClose={() => setSigningIn(null)}
        />
      ) : null}
    </>
  );
}
