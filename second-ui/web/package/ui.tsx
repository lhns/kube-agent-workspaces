// Ours: the few pieces our pages share, made of upstream's controls.
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from "react";

import { Button } from "../components/ui/button";
import { Checkbox } from "../components/ui/checkbox";
import {
  Dialog,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogPanel,
  DialogPopup,
  DialogTitle,
} from "../components/ui/dialog";
import { Input, type InputProps } from "../components/ui/input";
import { Select, SelectItem, SelectPopup, SelectTrigger, SelectValue } from "../components/ui/select";
import { Toggle, ToggleGroup } from "../components/ui/toggle-group";
import { cn } from "../lib/utils";
import { ApiError } from "./rules/client/api";

// A sentence of ours, to be shown as it is.
export class Said extends Error {}

// Never the technical text of anything but the platform's own sentences and ours.
export const problem = (error: unknown) =>
  error instanceof ApiError || error instanceof Said ? error.message : "Something went wrong here. Try again.";

// One read, again every so often; "reload" after a change.
export function useLoad<T>(load: () => Promise<T>, every: (data: T | undefined) => number | false = () => false) {
  const [state, setState] = useState<{ data?: T; error?: unknown }>({});
  const [round, setRound] = useState(0);
  const latest = useRef({ load, every });
  latest.current = { load, every };
  useEffect(() => {
    let gone = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      let data: T | undefined;
      try {
        data = await latest.current.load();
        if (gone) return;
        setState({ data });
      } catch (error) {
        if (gone) return;
        setState((was) => ({ ...was, error }));
      }
      const wait = latest.current.every(data);
      if (wait) timer = setTimeout(read, wait);
    };
    void read();
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  }, [round]);
  const reload = useCallback(() => setRound((n) => n + 1), []);
  return { data: state.data, error: state.error, reload };
}

// One action at a time, and what it said if it failed.
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const running = useRef(false);
  const run = useCallback(async (action: () => Promise<unknown>) => {
    if (running.current) return false;
    running.current = true;
    setBusy(true);
    setError("");
    try {
      await action();
      return true;
    } catch (e) {
      setError(problem(e));
      return false;
    } finally {
      running.current = false;
      setBusy(false);
    }
  }, []);
  return { busy, error, run };
}

export function Text({ tone = "muted", children, ...rest }: { tone?: "normal" | "muted" | "danger" | "warning"; children: ReactNode; "data-testid"?: string }) {
  const color = {
    normal: "text-foreground text-sm",
    muted: "text-muted-foreground text-xs",
    danger: "text-destructive text-sm",
    warning: "text-warning-foreground text-xs",
  }[tone];
  return (
    <p className={cn("wrap-anywhere", color)} {...rest}>
      {children}
    </p>
  );
}

export function Field({ label, hint, ...input }: { label: string; hint?: ReactNode } & InputProps) {
  const id = useId();
  return (
    <div className="space-y-1.5">
      <label className="block font-medium text-sm" htmlFor={id}>
        {label}
      </label>
      <Input id={id} autoCapitalize="none" autoCorrect="off" spellCheck={false} {...input} />
      {hint ? <Text>{hint}</Text> : null}
    </div>
  );
}

export function Check({ label, hint, checked, onChange }: { label: string; hint?: string; checked: boolean; onChange(on: boolean): void }) {
  return (
    <label className="flex cursor-pointer items-start gap-2.5">
      <Checkbox className="mt-0.5" checked={checked} onCheckedChange={(on) => onChange(on === true)} />
      <span className="min-w-0">
        <span className="wrap-anywhere block text-sm">{label}</span>
        {hint ? <span className="wrap-anywhere block text-muted-foreground text-xs">{hint}</span> : null}
      </span>
    </label>
  );
}

export function Choice({ label, value, options, onChange }: {
  label: string;
  value: string;
  options: ReadonlyArray<{ value: string; label: string }>;
  onChange(value: string): void;
}) {
  return (
    <div className="space-y-1.5">
      <div className="wrap-anywhere font-medium text-sm">{label}</div>
      <Select value={value} onValueChange={(next) => typeof next === "string" && onChange(next)}>
        <SelectTrigger className="w-full" aria-label={label}>
          <SelectValue>{options.find((o) => o.value === value)?.label ?? ""}</SelectValue>
        </SelectTrigger>
        <SelectPopup>
          {options.map((o) => (
            <SelectItem key={o.value} value={o.value}>
              {o.label}
            </SelectItem>
          ))}
        </SelectPopup>
      </Select>
    </div>
  );
}

// One of a few, as upstream's segmented control: not buttons, which would look like actions.
export function Segmented<T extends string>({ label, value, options, onChange }: {
  label: string;
  value: T;
  options: ReadonlyArray<{ value: T; label: string }>;
  onChange(value: T): void;
}) {
  return (
    <ToggleGroup
      variant="segmented"
      aria-label={label}
      value={[value]}
      onValueChange={(next) => {
        const chosen = options.find((o) => o.value === next[0]);
        if (chosen) onChange(chosen.value);
      }}
    >
      {options.map((o) => (
        <Toggle key={o.value} value={o.value}>
          {o.label}
        </Toggle>
      ))}
    </ToggleGroup>
  );
}

// A dialog. Closing it by any way calls onClose.
export function Modal({ title, description, footer, onClose, onSubmit, children }: {
  title: string;
  description?: string;
  footer?: ReactNode;
  onClose(): void;
  // What Enter in a field does.
  onSubmit?(): void;
  children?: ReactNode;
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogPopup className="max-w-md">
        <form
          className="contents"
          onSubmit={(event) => {
            event.preventDefault();
            onSubmit?.();
          }}
        >
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            {description ? <DialogDescription>{description}</DialogDescription> : null}
          </DialogHeader>
          <DialogPanel>{children}</DialogPanel>
          {footer ? <DialogFooter>{footer}</DialogFooter> : null}
        </form>
      </DialogPopup>
    </Dialog>
  );
}

// A dialog that does one thing and closes when the server accepted it.
export function Ask({ title, description, action, danger = false, ready = true, onSubmit, onClose, onDone, children }: {
  title: string;
  description?: string;
  action: string;
  danger?: boolean;
  ready?: boolean;
  onSubmit(): Promise<unknown>;
  onClose(): void;
  // Also after a refusal, which may mean the page is out of date.
  onDone?(): void;
  children?: ReactNode;
}) {
  const { busy, error, run } = useAction();
  const submit = async () => {
    if (!ready) return;
    const ok = await run(onSubmit);
    onDone?.();
    if (ok) onClose();
  };
  return (
    <Modal
      title={title}
      {...(description ? { description } : {})}
      onClose={onClose}
      onSubmit={() => void submit()}
      footer={
        <>
          <Button variant="outline" type="button" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant={danger ? "destructive" : "default"} disabled={busy || !ready}>
            {busy ? "Please wait…" : action}
          </Button>
        </>
      }
    >
      {children}
      {error ? <Text tone="danger" data-testid="kaw-dialog-error">{error}</Text> : null}
    </Modal>
  );
}
