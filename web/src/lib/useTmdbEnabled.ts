"use client";

import { useState, useEffect } from "react";
import { ApiGet } from "./client-api";
import { useManagePermission } from "./manage-permission";

export function useTmdbEnabled(): boolean {
  const { isAdmin } = useManagePermission();
  const [enabled, setEnabled] = useState(false);

  useEffect(() => {
    if (!isAdmin) {
      setEnabled(false);
      return;
    }
    let mounted = true;
    ApiGet("/manage/tmdb/config")
      .then((resp: any) => {
        if (mounted && resp?.code === 0) {
          const cfg = resp.data;
          setEnabled(Boolean(cfg?.enabled && (cfg?.configured || cfg?.apiKey?.trim())));
        }
      })
      .catch(() => {
        if (mounted) {
          setEnabled(false);
        }
      });
    return () => {
      mounted = false;
    };
  }, [isAdmin]);

  return enabled;
}
