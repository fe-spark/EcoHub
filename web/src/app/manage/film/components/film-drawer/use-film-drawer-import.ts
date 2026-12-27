"use client";

import { useCallback, useState, type MutableRefObject } from "react";
import type { FormInstance } from "antd";
import { ApiGet } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import type {
  FilmImportDuplicate,
  FilmImportLine,
  FilmImportPreviewResp,
} from "@/app/manage/components/cross-import-modal/types";
import type { FilmOption } from "@/app/manage/banners/view/types";
import {
  buildDisplaySourceName,
  buildFilmDetailFormValues,
  formatEpisodesToPlayLink,
  isWebPlayableVideoUrl,
} from "./utils";
import type { PlayLine } from "./types";

interface UseFilmDrawerImportOptions {
  primaryId: string;
  form: FormInstance;
  allCategoryListRef: MutableRefObject<any[]>;
  loadedDetailRef: MutableRefObject<any>;
  setLoadedDetail: (val: any) => void;
  setPlayOwnerSourceId: (val: string) => void;
  setPlayLines: (val: PlayLine[]) => void;
  setLineLinksMap: (val: Record<string, string>) => void;
  setLineNamesMap: (val: Record<string, string>) => void;
  onEditExistingFilm?: (mid: number) => void;
  onAfterPrefill?: (params: {
    sourceId: string;
    importSourceId: string;
    importSourceMid: number;
    name: string;
    dbId: number;
    pid: number;
    cName: string;
  }) => void;
}

export function useFilmDrawerImport({
  primaryId,
  form,
  allCategoryListRef,
  loadedDetailRef,
  setLoadedDetail,
  setPlayOwnerSourceId,
  setPlayLines,
  setLineLinksMap,
  setLineNamesMap,
  onEditExistingFilm,
  onAfterPrefill,
}: UseFilmDrawerImportOptions) {
  const { message } = useAppMessage();
  const [importPickerOpen, setImportPickerOpen] = useState(false);
  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importLoading, setImportLoading] = useState(false);
  const [importPreview, setImportPreview] = useState<FilmImportPreviewResp | null>(null);
  const [importOrigin, setImportOrigin] = useState<{
    sourceId: string;
    sourceName: string;
    sourceMid: number;
    syncLineNames: string[];
    originLineNameById: Record<string, string>;
  } | null>(null);
  const [importAutoSync, setImportAutoSync] = useState(true);
  const [importForceCreate, setImportForceCreate] = useState(false);

  const resetImportState = useCallback(() => {
    setImportPickerOpen(false);
    setImportModalOpen(false);
    setImportLoading(false);
    setImportPreview(null);
    setImportOrigin(null);
    setImportAutoSync(true);
    setImportForceCreate(false);
  }, []);

  const handleSelectCrossFilm = useCallback(
    async (film: FilmOption) => {
      const srcId = String(film.sourceId || "").trim();
      if (!srcId || !film.id) return;
      setImportPreview(null);
      setImportModalOpen(true);
      setImportLoading(true);
      try {
        const resp = await ApiGet<FilmImportPreviewResp>("/manage/film/import/preview", {
          sourceId: srcId,
          mid: film.id,
          targetSourceId: primaryId || undefined,
        });
        if (resp.code === 0 && resp.data) {
          setImportPreview(resp.data);
        } else {
          message.error(resp.msg || "获取预览失败");
          setImportModalOpen(false);
        }
      } catch {
        message.error("获取预览失败");
        setImportModalOpen(false);
      } finally {
        setImportLoading(false);
      }
    },
    [message, primaryId],
  );

  const handleConfirmPrefillImport = useCallback(
    (lines: FilmImportLine[], forceCreate: boolean) => {
      if (!importPreview || lines.length === 0) return;
      const d = importPreview.detail;
      const suggested = importPreview.suggestedCid
        ? allCategoryListRef.current.find(
            (c: any) => Number(c.id) === Number(importPreview.suggestedCid),
          )
        : null;
      const cat = suggested
        ? {
            cid: Number(suggested.id),
            pid: Number(suggested.pid <= 0 ? suggested.id : suggested.pid),
            cName: suggested.name,
          }
        : { cid: undefined, pid: 0, cName: "" };

      const displaySiteName = importPreview.sourceName || importPreview.sourceId;
      const formattedLines: PlayLine[] = lines.map((l) => ({
        id: `${primaryId}#${l.groupIndex}`,
        sourceId: primaryId,
        name: buildDisplaySourceName(displaySiteName, l.groupName, l.groupIndex, lines.length),
        rawName: l.groupName,
        webPlayable: l.links.some((ep) => isWebPlayableVideoUrl(ep.link)),
        linkList: l.links,
      }));
      const initialLinks: Record<string, string> = {};
      const initialNames: Record<string, string> = {};
      const originLineNameById: Record<string, string> = {};
      formattedLines.forEach((l) => {
        initialLinks[l.id] = formatEpisodesToPlayLink(l.linkList);
        initialNames[l.id] = l.rawName || l.name;
        originLineNameById[l.id] = l.rawName || l.name;
      });
      const firstLine = formattedLines[0];

      loadedDetailRef.current = { picture: d.picture, pictureSlide: d.pictureSlide };
      setLoadedDetail({ picture: d.picture, pictureSlide: d.pictureSlide });
      setPlayOwnerSourceId(primaryId);
      setPlayLines(formattedLines);
      setLineLinksMap(initialLinks);
      setLineNamesMap(initialNames);
      setImportOrigin({
        sourceId: importPreview.sourceId,
        sourceName: importPreview.sourceName,
        sourceMid: importPreview.sourceMid,
        syncLineNames: lines.map((l) => l.groupName),
        originLineNameById,
      });
      setImportAutoSync(true);
      setImportForceCreate(forceCreate);
      form.setFieldsValue({
        ...buildFilmDetailFormValues(
          {
            id: 0,
            name: d.name,
            subTitle: d.subTitle,
            director: d.director,
            actor: d.actor,
            writer: d.writer,
            releaseDate: d.releaseDate,
            area: d.area,
            language: d.language,
            year: d.year,
            initial: d.initial,
            classTag: d.classTag,
            remarks: d.remarks,
            state: d.state,
            hits: d.hits,
            dbId: d.dbId,
            descriptor: { dbScore: d.dbScore },
            content: d.content || d.blurb,
          },
          cat,
          false,
          d.picture,
          d.pictureSlide,
          firstLine,
          firstLine ? initialLinks[firstLine.id] : "",
        ),
        sourceId: primaryId,
      });
      setImportModalOpen(false);
      setImportPickerOpen(false);
      onAfterPrefill?.({
        sourceId: primaryId,
        importSourceId: importPreview.sourceId,
        importSourceMid: importPreview.sourceMid,
        name: String(d.name || "").trim(),
        dbId: Number(d.dbId) || 0,
        pid: Number(cat.pid) || 0,
        cName: String(cat.cName || "").trim(),
      });
      message.success(suggested ? "已带入表单" : "已带入表单，请选择分类");
    },
    [
      allCategoryListRef,
      form,
      importPreview,
      loadedDetailRef,
      message,
      onAfterPrefill,
      primaryId,
      setLineLinksMap,
      setLineNamesMap,
      setLoadedDetail,
      setPlayLines,
      setPlayOwnerSourceId,
    ],
  );

  const handleUseDuplicate = useCallback(
    (dup: FilmImportDuplicate) => {
      setImportModalOpen(false);
      setImportPickerOpen(false);
      if (dup.mid > 0 && onEditExistingFilm) {
        onEditExistingFilm(dup.mid);
      }
    },
    [onEditExistingFilm],
  );

  return {
    importPickerOpen,
    setImportPickerOpen,
    importModalOpen,
    setImportModalOpen,
    importLoading,
    importPreview,
    importOrigin,
    importAutoSync,
    setImportAutoSync,
    importForceCreate,
    resetImportState,
    handleSelectCrossFilm,
    handleConfirmPrefillImport,
    handleUseDuplicate,
  };
}
