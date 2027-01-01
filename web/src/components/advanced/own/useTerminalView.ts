// Which view a session's terminal is shown in: the daemon that has the session says what it can
// give. The own view also goes back to tmux's when what comes is not its protocol.

import { useCallback, useEffect, useRef, useState } from "react";
import { onBack } from "@/lib/networkBack";
import { createReconnectBackoff } from "../reconnectBackoff";
import { findRefusal } from "../terminalRefusal";
import type { TerminalView } from "../terminalStream";

interface Options {
  connectUrl: string;
  /** Without it there is tmux's view only. */
  getViews?: () => Promise<TerminalView[]>;
}

export function useTerminalView({ connectUrl, getViews }: Options) {
  const [decided, setDecided] = useState<{ url: string; view: TerminalView } | null>(null);
  const isAsking = Boolean(getViews) && decided?.url !== connectUrl;

  useEffect(() => {
    if (!getViews || decided?.url === connectUrl) return;
    const backoff = createReconnectBackoff();
    let timer: number | undefined;
    let isOver = false;
    const ask = async () => {
      window.clearTimeout(timer);
      let failure: unknown;
      const views = await getViews().catch((error: unknown) => {
        failure = error;
        return null;
      });
      if (isOver) return;
      if (views) return setDecided({ url: connectUrl, view: views[0] ?? "tmux" });
      // A refusal for good: tmux's view asks again, and says why.
      const refusal = await findRefusal(() => Promise.reject(failure));
      if (isOver) return;
      if (refusal && !refusal.mayPass) return setDecided({ url: connectUrl, view: "tmux" });
      timer = window.setTimeout(ask, backoff.next() ?? 15_000);
    };
    void ask();
    const stopHearing = onBack(() => void ask());
    return () => {
      isOver = true;
      window.clearTimeout(timer);
      stopHearing();
    };
    // getViews is a new function at each render, for the same session.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connectUrl, decided]);

  const fallBack = useCallback(() => setDecided({ url: connectUrl, view: "tmux" }), [connectUrl]);
  const getViewsRef = useRef(getViews)
  getViewsRef.current = getViews;
  /** For an own view that does not connect: a daemon that started again may give tmux's only. */
  const askAgain = useCallback(() => {
    void getViewsRef.current?.().then(
      (views) => {
        if (views[0] !== "own") setDecided({ url: connectUrl, view: "tmux" });
      },
      // It does not answer: the connection goes on trying.
      () => {},
    );
  }, [connectUrl]);

  const view: TerminalView | null = !getViews ? "tmux" : isAsking ? null : decided!.view;
  return { view, fallBack, askAgain };
}
