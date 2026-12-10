import { useEffect, useRef, useState } from "react";

import { isAbortError } from "../api/client";

export interface ApiState<T> {
  data?: T;
  error?: Error;
  loading: boolean;
  reload: () => void;
}

export interface UseApiOptions {
  intervalMs?: number;
}

/**
 * Fetches one API resource and optionally polls it after each completion.
 *
 * A poll never turns the page back into a loading state: the previous data
 * stays visible while the request is in flight. Explicit reloads do show the
 * loading state so the operator gets feedback.
 */
export function useApi<T>(
  fetcher: (signal: AbortSignal) => Promise<T>,
  deps: readonly unknown[],
  options: UseApiOptions = {}
): ApiState<T> {
  const [data, setData] = useState<T>();
  const [error, setError] = useState<Error>();
  const [loading, setLoading] = useState(true);
  const [tick, setTick] = useState(0);

  const fetcherRef = useRef(fetcher);
  fetcherRef.current = fetcher;
  const intervalRef = useRef(options.intervalMs ?? 0);
  intervalRef.current = options.intervalMs ?? 0;
  const hasDataRef = useRef(false);

  useEffect(() => {
    const controller = new AbortController();
    let active = true;
    let timer: number | undefined;

    const run = async (showLoading: boolean) => {
      if (showLoading) {
        setLoading(true);
      }
      try {
        const result = await fetcherRef.current(controller.signal);
        if (!active) {
          return;
        }
        hasDataRef.current = true;
        setData(result);
        setError(undefined);
      } catch (caught) {
        if (!active || controller.signal.aborted || isAbortError(caught)) {
          return;
        }
        setError(caught instanceof Error ? caught : new Error(String(caught)));
      } finally {
        if (!active) {
          return;
        }
        setLoading(false);
        if (intervalRef.current > 0) {
          timer = window.setTimeout(() => {
            void run(false);
          }, intervalRef.current);
        }
      }
    };

    void run(!hasDataRef.current);

    return () => {
      active = false;
      controller.abort();
      if (timer !== undefined) {
        window.clearTimeout(timer);
      }
    };
    // deps is the caller-owned dependency list.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);

  return {
    data,
    error,
    loading,
    reload: () => {
      hasDataRef.current = false;
      setTick((value) => value + 1);
    }
  };
}
