import { accountRequest, AccountRequestError } from "./account-api";
import { readProgressDraft, removeProgressDraft, writeProgressDraft, type Position } from "./cloud-progress-draft";

export const SYNC_INTERVAL_MS = 30000;
const MAX_RETRY_DELAY_MS = 60000;
type SyncPhase = "ready" | "writing" | "stopped";

export type SyncIssue = { kind: "retrying" | "session" | "forbidden" };

export function createProgressSync(
  accountID: number | undefined,
  mid: string,
  initialRevision: string | undefined,
  report: (issue: SyncIssue | null) => void,
) {
  const state = {
    accountID,
    mid,
    draftKey: `ecohub:watch-draft:${accountID ?? ""}`,
    revision: initialRevision ?? "",
    latest: null as Position | null,
    phase: "ready" as SyncPhase,
    attemptedAt: 0,
    storedAt: 0,
    last: null as Position | null,
    saved: null as Position | null,
    queued: false,
    failCount: 0,
    retryAt: 0,
    retryDelay: SYNC_INTERVAL_MS,
  };

  const discardDraft = () => {
    removeProgressDraft(state.draftKey, state.mid, state.storedAt);
    state.storedAt = 0;
  };

  const preserveDraft = (position: Position, revision: string) => {
    const savedAt = Date.now();
    if (writeProgressDraft(state.draftKey, { mid: state.mid, revision, position, savedAt })) {
      state.storedAt = savedAt;
    }
  };

  const flush = async (force = false) => {
    if (state.phase === "writing") {
      if (force && state.latest) state.queued = true;
      return;
    }
    if (!force && Date.now() < state.retryAt) {
      if (state.latest) preserveDraft(state.latest, state.revision);
      return;
    }
    if (!state.accountID || !state.latest || state.phase !== "ready") return;
    const account = { id: state.accountID };
    const film = encodeURIComponent(state.mid);
    state.phase = "writing";
    state.attemptedAt = Date.now();
    try {
      const item = state.latest;
      state.latest = null;
      preserveDraft(item, state.revision);
      const writtenAt = state.storedAt;
      try {
        const data = await accountRequest<{ revision: string }>(account, `/history/${film}`, {
          method: "PUT",
          keepalive: true,
          body: JSON.stringify(item),
        });
        state.revision = data.revision ?? state.revision;
        state.saved = item;
        state.failCount = 0;
        state.retryAt = 0;
        state.retryDelay = SYNC_INTERVAL_MS;
        if (writtenAt === state.storedAt) discardDraft();
        else if (state.latest) preserveDraft(state.latest, state.revision);
        report(null);
      } catch (err) {
        state.latest ??= item;
        throw err;
      }
    } catch (err) {
      const kind =
        err instanceof AccountRequestError && err.recovery
          ? "session"
          : err instanceof AccountRequestError && err.status === 403
            ? "forbidden"
            : "retrying";
      if (kind !== "retrying") {
        state.phase = "stopped";
        report({ kind });
      } else {
        state.failCount += 1;
        state.retryAt = Date.now() + state.retryDelay;
        state.retryDelay = Math.min(MAX_RETRY_DELAY_MS, state.retryDelay * 2);
        if (state.latest) preserveDraft(state.latest, state.revision);
        if (state.failCount >= 2) report({ kind });
      }
    } finally {
      if (state.phase === "writing") state.phase = "ready";
      if (state.queued) {
        state.queued = false;
        void flush();
      }
    }
  };

  let restored: Position | undefined;
  function resumeDraft() {
    if (restored) return restored;
    if (!accountID || initialRevision === undefined || state.latest || state.phase !== "ready") return;
    const draft = readProgressDraft(state.draftKey);
    if (!draft || draft.mid !== mid) return;
    state.storedAt = draft.savedAt;
    if (state.revision !== draft.revision) {
      discardDraft();
      return;
    }
    restored = state.last = state.latest = draft.position;
    void flush();
    return draft.position;
  }

  function leave() {
    if (state.phase !== "stopped" && state.latest) {
      preserveDraft(state.latest, state.revision);
    }
    void flush(true);
  }

  function tick() {
    if (Date.now() - state.attemptedAt < SYNC_INTERVAL_MS) return;
    const { latest, saved } = state;
    if (
      !state.retryAt &&
      latest &&
      saved &&
      latest.sourceId === saved.sourceId &&
      latest.episodeIndex === saved.episodeIndex &&
      latest.episode === saved.episode &&
      latest.duration === saved.duration &&
      Math.abs(latest.currentTime - saved.currentTime) < 5
    )
      return;
    void flush();
  }

  function save({ sourceId, episodeIndex, episode, currentTime, duration }: Position) {
    if (!accountID || state.phase === "stopped") return;
    const prev = state.last;
    const changed =
      prev && (prev.sourceId !== sourceId || prev.episodeIndex !== episodeIndex || prev.episode !== episode);
    if (prev && !changed && prev.currentTime === currentTime && prev.duration === duration) return;
    state.last = state.latest = { sourceId, episodeIndex, episode, currentTime, duration };
    if (changed) {
      preserveDraft(state.latest, state.revision);
      void flush(true);
      return;
    }
    tick();
  }

  return { resumeDraft, leave, save, flush, tick };
}
