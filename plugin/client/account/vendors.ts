// The vendors as the user knows them: one that can be used by subscription and by API key is one.
// The server has a provider for each way. No React, so that node can test it.
import type { Vendor } from "../api";

export interface Way {
  provider: Vendor;
  // What tells the ways of a vendor apart.
  label: string;
}

export interface VendorChoice {
  id: string;
  label: string;
  // The subscription first. One way: there is nothing to choose.
  ways: Way[];
}

// The ways of the vendors that have two. OpenAI's ChatGPT subscription is another line here.
const joined = [
  {
    id: "claude",
    label: "Claude",
    ways: [
      { provider: "claude", label: "Subscription" },
      { provider: "anthropic", label: "API key" },
    ],
  },
];

export function vendorChoices(providers: readonly Vendor[]): VendorChoice[] {
  const choices: VendorChoice[] = [];
  for (const provider of providers) {
    const group = joined.find((g) => g.ways.some((w) => w.provider === provider.id));
    if (!group) {
      choices.push({ id: provider.id, label: provider.label, ways: [{ provider, label: provider.label }] });
      continue;
    }
    if (choices.some((c) => c.id === group.id)) continue;
    const ways = group.ways.flatMap((way) => {
      const found = providers.find((p) => p.id === way.provider);
      return found ? [{ provider: found, label: way.label }] : [];
    });
    choices.push({ id: group.id, label: group.label, ways });
  }
  return choices;
}

// "Claude · Subscription".
export function vendorName(providers: readonly Vendor[], id: string): string {
  const choice = vendorChoices(providers).find((c) => c.ways.some((w) => w.provider.id === id));
  if (!choice) return id;
  const way = choice.ways.find((w) => w.provider.id === id)!;
  return choice.ways.length > 1 ? `${choice.label} · ${way.label}` : choice.label;
}

// A Claude token and an API key look alike enough to be pasted in each other's place.
export function otherKind(provider: string, pasted: string): { provider: string; text: string; button: string } | null {
  const key = pasted.trim();
  if (provider === "anthropic" && key.startsWith("sk-ant-oat")) {
    return { provider: "claude", text: "That is a subscription's token, not an API key.", button: "Add it as a subscription" };
  }
  if (provider === "claude" && key.startsWith("sk-ant-api")) {
    return { provider: "anthropic", text: "That is an API key, not a subscription's token.", button: "Add it as an API key" };
  }
  return null;
}
