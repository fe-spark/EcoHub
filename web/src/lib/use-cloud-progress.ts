"use client";

import { useEffect, useState } from "react";
import { useViewerAccount } from "@/lib/viewer-account";

import { buildPlayPath } from "@/lib/playNavigation";
import { createProgressSync, SYNC_INTERVAL_MS, type SyncIssue } from "./progress-sync";
import { type Position } from "@/lib/cloud-progress-draft";

export function useCloudProgress(mid: string, initialRevision?: string, resume = false) {
  const accountID = useViewerAccount()?.id;
  const [report, setReport] = useState<{ scope: object; issue: SyncIssue | null } | null>(null);
  // Only a different account or film starts a new writer. Same-film RSC
  // navigations may carry a revision older than an in-flight client write.
  function createWriter() {
    const sync = createProgressSync(accountID, mid, initialRevision, (issue) => setReport({ scope: sync, issue }));
    return { accountID, mid, sync, restore: Boolean(accountID && resume) };
  }
  const [writer, setWriter] = useState(createWriter);
  if (writer.accountID !== accountID || writer.mid !== mid) setWriter(createWriter());
  const { sync, restore } = writer;
  const [resumeDraft, setResumeDraft] = useState<{ scope: typeof sync; position?: Position } | null>(null);
  const issue = report?.scope === sync ? report.issue : null;

  useEffect(() => {
    if (!accountID) return;
    if (restore) setResumeDraft({ scope: sync, position: sync.resumeDraft() });
    const onLeave = sync.leave;
    const onRetry = () => void sync.flush(true);
    const onVisibility = () => {
      if (document.hidden) onLeave();
    };
    const onPause = (event: Event) => {
      if (event.target instanceof HTMLVideoElement) void sync.flush(true);
    };
    document.addEventListener("visibilitychange", onVisibility);
    document.addEventListener("pause", onPause, true);
    window.addEventListener("pagehide", onLeave);
    window.addEventListener("online", onRetry);
    const timer = window.setInterval(sync.tick, SYNC_INTERVAL_MS);
    return () => {
      window.removeEventListener("pagehide", onLeave);
      window.removeEventListener("online", onRetry);
      document.removeEventListener("visibilitychange", onVisibility);
      document.removeEventListener("pause", onPause, true);
      window.clearInterval(timer);
      onLeave();
    };
  }, [accountID, restore, sync]);

  function useCloudRecord() {
    if (issue?.kind !== "conflict") return;
    window.location.replace(issue.remote ? buildPlayPath(mid) : "/history");
  }

  return {
    save: sync.save,
    issue,
    useCloudRecord,
    restoring: restore && resumeDraft?.scope !== sync,
    resumePosition: resume && resumeDraft?.scope === sync ? resumeDraft.position : null,
  };
}
