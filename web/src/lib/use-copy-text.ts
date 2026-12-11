import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { useI18n } from "./use-i18n";
import { errorMessage } from "./utils";

// Clipboard copy with transient "copied" feedback. One implementation for
// the token reveal bars and the build badge: the timer is always cleaned
// up on unmount or re-copy, instead of a raw setTimeout per call site.
export function useCopyText(resetMs = 1600) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => () => window.clearTimeout(timer.current), []);

  const copy = async (text: string, opts?: { silent?: boolean }): Promise<boolean> => {
    try {
      await navigator.clipboard.writeText(text);
    } catch (cause) {
      if (!opts?.silent) toast.error(errorMessage(cause, () => t("state.networkError")));
      return false;
    }
    setCopied(true);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setCopied(false), resetMs);
    if (!opts?.silent) toast(t("action.copied"));
    return true;
  };

  return { copied, copy };
}
