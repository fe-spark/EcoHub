import { accountRequest, AccountRequestError, type CloudHistoryItem } from "./account-api";
import { readProgressDraft, removeProgressDraft, writeProgressDraft, type Position } from "./cloud-progress-draft";
export const SYNC_INTERVAL_MS = 30000;
type SyncPhase = "ready" | "writing" | "reviewing" | "review-pending" | "stopped";

export type SyncIssue =
  | { kind: "retrying" | "session" | "forbidden" }
  | { kind: "conflict"; remote: CloudHistoryItem | null };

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
    revision: initialRevision,
    latest: null as Position | null,
    phase: "ready" as SyncPhase,
    attemptedAt: 0,
    storedAt: 0,
    last: null as Position | null,
    saved: null as Position | null,
    queued: false,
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
      if (state.latest && state.revision !== undefined) preserveDraft(state.latest, state.revision);
      return;
    }
    if (!state.accountID || !state.latest || (state.phase !== "ready" && state.phase !== "review-pending")) return;
    const account = { id: state.accountID };
    const film = encodeURIComponent(state.mid);
    const readLatest = async (hadConflict: boolean) => {
      const [remote] = await accountRequest<CloudHistoryItem[]>(account, `/history?mid=${film}`);
      if (hadConflict || remote) {
        state.phase = "stopped";
        state.latest = null;
        discardDraft();
        report({ kind: "conflict", remote: remote ?? null });
      } else {
        state.revision = "";
      }
    };
    const hadConflict = state.phase === "review-pending";
    state.phase = hadConflict ? "reviewing" : "writing";
    state.attemptedAt = Date.now();
    try {
      if (hadConflict || state.revision === undefined) await readLatest(hadConflict);
      if (!state.latest || state.revision === undefined) return;
      const item = state.latest;
      state.latest = null;
      preserveDraft(item, state.revision);
      const writtenAt = state.storedAt;
      try {
        const data = await accountRequest<{ revision: string }>(account, `/history/${film}`, {
          method: "PUT",
          keepalive: true,
          body: JSON.stringify({
            baseRevision: state.revision,
            ...item,
          }),
        });
        state.revision = data.revision;
        state.saved = item;
        state.retryAt = 0;
        state.retryDelay = SYNC_INTERVAL_MS;
        if (writtenAt === state.storedAt) discardDraft();
        else if (state.latest) preserveDraft(state.latest, data.revision);
        report(null);
      } catch (err) {
        state.latest ??= item;
        if (!(err instanceof AccountRequestError) || err.status !== 409 || err.recovery) throw err;
        state.phase = "reviewing";
        await readLatest(true);
      }
    } catch (err) {
      const kind =
        err instanceof AccountRequestError && err.recovery
          ? "session"
          : err instanceof AccountRequestError && err.status === 403
            ? "forbidden"
            : "retrying";
      if (kind !== "retrying") state.phase = "stopped";
      else {
        state.retryAt = Date.now() + state.retryDelay;
        state.retryDelay = Math.min(300000, state.retryDelay * 2);
        if (state.latest && state.revision !== undefined) preserveDraft(state.latest, state.revision);
      }
      report({ kind });
    } finally {
      if (state.phase === "reviewing") state.phase = "review-pending";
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
    if (state.phase !== "stopped" && state.latest && state.revision !== undefined)
      preserveDraft(state.latest, state.revision);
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
      if (state.revision !== undefined) preserveDraft(state.latest, state.revision);
      void flush(true);
      return;
    }
    tick();
  }

  return { resumeDraft, leave, save, flush, tick };
}
