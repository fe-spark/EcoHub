import React from "react";
import type { PlayLine } from "./types";
import type { FilmImportOverrides, FilmImportReq } from "@/app/manage/components/cross-import-modal/types";
export const SYNTHETIC_CATEGORY_ID_OFFSET = 100_000_000;

export function isSourcePlayLine(line: PlayLine | null | undefined, sourceId: string): boolean {
  if (!line || !sourceId) return false;
  return (
    line.sourceId === sourceId ||
    line.id === sourceId ||
    Boolean(line.id?.startsWith(`${sourceId}#`))
  );
}

export function formatCategoryNodes(nodes: any[], disableSyntheticParents = false): any[] {
  if (!nodes || nodes.length === 0) return [];
  return nodes.map((node) => {
    const children = node.children?.length
      ? formatCategoryNodes(node.children, disableSyntheticParents)
      : undefined;
    const isSyntheticParent =
      disableSyntheticParents && Number(node.id) >= SYNTHETIC_CATEGORY_ID_OFFSET && Boolean(children?.length);
    return {
      title: node.name,
      label: node.name,
      value: Number(node.id),
      key: String(node.id),
      ...(isSyntheticParent ? { selectable: false } : {}),
      ...(children ? { children } : {}),
    };
  });
}

export function flattenCategoryNodes(nodes: any[]): any[] {
  const list: any[] = [];
  const walk = (items: any[]) => {
    for (const item of items) {
      list.push(item);
      if (item.children?.length) walk(item.children);
    }
  };
  walk(nodes || []);
  return list;
}

export function resolveCategoryFields(filmData: any, catList: any[]) {
  const desc = filmData.descriptor || {};
  const cName = desc.cName || filmData.cName || "";
  const rawCid = Number(filmData.rawCid || 0);
  const directCid = Number(filmData.cid || 0);
  const matched =
    (rawCid && catList?.find((c: any) => Number(c.id) === rawCid)) ||
    (cName && catList?.find((c: any) => c.name === cName)) ||
    (directCid && catList?.find((c: any) => Number(c.id) === directCid)) ||
    null;
  return {
    cid: matched ? Number(matched.id) : (rawCid || directCid || undefined),
    pid: matched ? Number(matched.pid <= 0 ? matched.id : matched.pid) : Number(filmData.pid || 0),
    cName: matched ? matched.name : cName,
  };
}

export function renderDrawerRequiredMark(
  label: React.ReactNode,
  { required }: { required: boolean }
) {
  if (required) return label;
  if (
    React.isValidElement(label) &&
    (label.props as Record<string, any>)?.[ "data-no-optional" ]
  ) {
    return label;
  }
  return (
    <>
      {label}
      <span className="ant-form-item-optional">（可选）</span>
    </>
  );
}

export function buildDisplaySourceName(
  siteName: string,
  rawName: string,
  index: number,
  total: number,
): string {
  const site = String(siteName || "").trim();
  const raw = String(rawName || "").trim();
  if (!site) {
    if (raw) return raw;
    return total > 1 ? `播放源${index + 1}` : "默认源";
  }
  if (total <= 1) return site;
  if (raw) return `${site}-${raw}`;
  return `${site}-线路${index + 1}`;
}

export function isWebPlayableVideoUrl(link: string): boolean {
  const raw = String(link || "").trim();
  if (!raw) return false;
  let path = raw;
  try {
    const parsed = new URL(raw);
    const scheme = parsed.protocol.replace(":", "").toLowerCase();
    if (scheme !== "http" && scheme !== "https") return false;
    path = parsed.pathname;
  } catch {
    if (/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(raw)) return false;
    path = raw.split("?")[0].split("#")[0];
  }
  const lower = path.toLowerCase();
  return (
    lower.endsWith(".m3u8") ||
    lower.endsWith(".mp4") ||
    lower.endsWith(".flv") ||
    lower.endsWith(".webm")
  );
}

export function formatEpisodesToPlayLink(linkList: { episode: string; link: string }[]): string {
  if (!Array.isArray(linkList) || linkList.length === 0) return "";
  return linkList.map((item) => `${item.episode}$${item.link}`).join("#");
}

export function parsePlayLinkToEpisodes(raw: string): { episode: string; link: string }[] {
  if (!raw || !raw.trim()) return [];
  const parts = raw.split("#");
  const list: { episode: string; link: string }[] = [];
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i].trim();
    if (!part) continue;
    const dollarIdx = part.indexOf("$");
    if (dollarIdx >= 0) {
      const episode = part.substring(0, dollarIdx).trim() || `第${String(i + 1).padStart(2, "0")}集`;
      const link = part.substring(dollarIdx + 1).trim();
      if (link) {
        list.push({ episode, link });
      }
    } else {
      list.push({ episode: `第${String(i + 1).padStart(2, "0")}集`, link: part });
    }
  }
  return list;
}

export function mergePlayLinesForSave(
  ownerLines: PlayLine[],
  lineLinksMap: Record<string, string>,
  singlePlayLink?: string,
  singlePlayForm?: string,
  lineNamesMap?: Record<string, string>,
): { playLink?: string; playFrom?: string[]; playForm?: string } {
  if (ownerLines.length > 1) {
    const playFromList: string[] = [];
    const playLinkList: string[] = [];
    for (const l of ownerLines) {
      const k = l.id || l.name;
      const link =
        lineLinksMap[k] !== undefined
          ? lineLinksMap[k]
          : formatEpisodesToPlayLink(l.linkList || []);
      const lineName = (lineNamesMap?.[k] ?? l.rawName ?? l.name ?? l.id ?? "").trim();
      if (link && link.trim()) {
        playFromList.push(lineName || l.rawName || l.name || l.id);
        playLinkList.push(link.trim());
      }
    }
    if (playLinkList.length > 0) {
      return {
        playLink: playLinkList.join("$$$"),
        playFrom: playFromList,
        playForm: playFromList.join("$$$"),
      };
    }
  } else if (singlePlayLink && singlePlayLink.trim()) {
    const firstKey = ownerLines[0] ? ownerLines[0].id || ownerLines[0].name : "";
    const mappedName = firstKey ? lineNamesMap?.[firstKey] : undefined;
    const singleForm = (mappedName ?? singlePlayForm ?? ownerLines[0]?.rawName ?? ownerLines[0]?.name ?? "默认播放").trim() || "默认播放";
    return {
      playLink: singlePlayLink.trim(),
      playFrom: [singleForm],
      playForm: singleForm,
    };
  }
  return {};
}

export function buildFilmDetailFormValues(
  filmData: Record<string, unknown>,
  cat: { cid?: number; pid?: number; cName?: string },
  isCustom: boolean,
  customPic: string,
  slidePic: string,
  ownerLine?: { id?: string; name?: string; rawName?: string },
  formattedPlayLink?: string,
) {
  const desc = (filmData.descriptor as Record<string, unknown> | undefined) || {};
  return {
    id: filmData.id,
    name: filmData.name || "",
    subTitle: desc.subTitle || filmData.subTitle || "",
    cid: cat.cid,
    pid: cat.pid,
    cName: cat.cName,
    followPosterSource: !isCustom,
    picture: customPic,
    pictureSlide: slidePic,
    director: desc.director || filmData.director || "",
    actor: desc.actor || filmData.actor || "",
    writer: desc.writer || filmData.writer || "",
    releaseDate: desc.releaseDate || filmData.releaseDate || "",
    area: desc.area || filmData.area || "",
    language: desc.language || filmData.language || "",
    year: desc.year || (filmData.year ? String(filmData.year) : "") || "",
    initial: desc.initial || filmData.initial || "",
    classTag: desc.classTag || filmData.classTag || "",
    remarks: desc.remarks || filmData.remarks || "",
    state: desc.state || filmData.state || "",
    hits: Number(desc.hits || filmData.hits) || 0,
    playForm: ownerLine?.rawName || ownerLine?.name || ownerLine?.id || "",
    playLink: formattedPlayLink || "",
    dbId: Number(desc.dbId || filmData.dbId) || 0,
    dbScore: desc.dbScore || (filmData.score ? String(filmData.score) : "") || "",
    content: desc.content || filmData.content || desc.blurb || filmData.blurb || "",
  };
}

export function buildCrossImportPayload(params: {
  primaryId: string;
  sourceId: string;
  sourceMid: number;
  syncLineNames: string[];
  originLineNameById?: Record<string, string>;
  autoSync: boolean;
  forceCreate: boolean;
  values: Record<string, any>;
  sourcePic: string;
  sourceSlide: string;
  ownerLines: PlayLine[];
  lineLinksMap: Record<string, string>;
  lineNamesMap: Record<string, string>;
}): FilmImportReq | null {
  const {
    primaryId,
    sourceId,
    sourceMid,
    syncLineNames,
    originLineNameById,
    autoSync,
    forceCreate,
    values,
    sourcePic,
    sourceSlide,
    ownerLines,
    lineLinksMap,
    lineNamesMap,
  } = params;

  const customLines: Array<{ name: string; links: Array<{ episode: string; link: string }> }> = [];
  const activeSyncNames: string[] = [];
  if (ownerLines.length > 1) {
    for (const l of ownerLines) {
      const k = l.id || l.name;
      const raw = lineLinksMap[k] !== undefined ? lineLinksMap[k] : formatEpisodesToPlayLink(l.linkList || []);
      const links = parsePlayLinkToEpisodes(raw);
      if (links.length === 0) continue;
      const lineName = String(lineNamesMap[k] ?? l.rawName ?? l.name ?? l.id ?? "").trim() || "默认线路";
      customLines.push({ name: lineName, links });
      activeSyncNames.push(originLineNameById?.[k] || lineName);
    }
  } else {
    const firstKey = ownerLines[0] ? ownerLines[0].id || ownerLines[0].name : "";
    const fallbackRaw = firstKey
      ? (lineLinksMap[firstKey] !== undefined ? lineLinksMap[firstKey] : formatEpisodesToPlayLink(ownerLines[0]?.linkList || []))
      : "";
    const raw = String(values.playLink !== undefined ? values.playLink : fallbackRaw);
    const links = parsePlayLinkToEpisodes(raw);
    if (links.length > 0) {
      const firstKey = ownerLines[0] ? ownerLines[0].id || ownerLines[0].name : "";
      const mappedName = firstKey ? lineNamesMap[firstKey] : undefined;
      const lineName = String(mappedName ?? values.playForm ?? ownerLines[0]?.rawName ?? ownerLines[0]?.name ?? "默认播放").trim() || "默认播放";
      customLines.push({ name: lineName, links });
      if (firstKey && originLineNameById?.[firstKey]) {
        activeSyncNames.push(originLineNameById[firstKey]);
      } else if (syncLineNames.length > 0) {
        activeSyncNames.push(...syncLineNames);
      } else {
        activeSyncNames.push(lineName);
      }
    }
  }
  if (customLines.length === 0) return null;
  const effectiveSyncLineNames = activeSyncNames.length > 0 ? activeSyncNames : syncLineNames;

  const isCustom = !values.followPosterSource;
  const customPic = isCustom ? String(values.picture || "").trim() : "";
  const customSlide = isCustom ? String(values.pictureSlide || "").trim() : "";
  const overrides: FilmImportOverrides = {
    name: String(values.name || "").trim(),
    subTitle: String(values.subTitle || "").trim(),
    year: String(values.year || "").trim(),
    area: String(values.area || "").trim(),
    language: String(values.language || "").trim(),
    remarks: String(values.remarks || "").trim(),
    state: String(values.state || "").trim(),
    dbId: Number(values.dbId) || 0,
    dbScore: String(values.dbScore || "").trim(),
    hits: Number(values.hits) || 0,
    classTag: String(values.classTag || "").trim(),
    director: String(values.director || "").trim(),
    actor: String(values.actor || "").trim(),
    writer: String(values.writer || "").trim(),
    releaseDate: String(values.releaseDate || "").trim(),
    initial: String(values.initial || "").trim(),
    content: String(values.content || "").trim(),
    blurb: String(values.content || "").trim(),
    picture: isCustom ? (sourcePic || customPic) : (sourcePic || String(values.picture || "").trim()),
    pictureSlide: isCustom ? (sourceSlide || customSlide) : (sourceSlide || String(values.pictureSlide || "").trim()),
    customPicture: customPic,
    customPictureSlide: customSlide,
    isCustomPicture: isCustom,
  };

  return {
    expectedPrimaryId: primaryId,
    sourceId,
    sourceMid,
    customLines,
    syncLineNames: effectiveSyncLineNames,
    autoSync,
    cid: Number(values.cid),
    pid: Number(values.pid) || 0,
    cName: String(values.cName || "").trim(),
    overrides,
    forceCreate,
  };
}
