import { useCallback, useEffect, useState } from "react";
import { api } from "../api/client";
export function useData<T>(path: string) {
  const [data, setData] = useState<T>(),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(true);
  const load = useCallback(async () => {
    setBusy(true);
    setError("");
    try {
      setData(await api<T>(path));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }, [path]);
  useEffect(() => {
    void load();
  }, [load]);
  return { data, setData, error, setError, busy, load };
}
