"use client";

import React, { useState, useEffect, useMemo, useRef, useCallback } from "react";
import {
  Button,
  Drawer,
  Form,
  Input,
  Space,
  Spin,
  Tag,
} from "antd";
import { ImportOutlined, VideoCameraOutlined } from "@ant-design/icons";
import { API_PRIMARY_MISMATCH, ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { useManagePermission } from "@/lib/manage-permission";
import { usePrimarySource } from "@/lib/manage-primary";
import { useTmdbEnabled } from "@/lib/useTmdbEnabled";
import { isAllowedImageFile } from "@/lib/imageUpload";
import TmdbModal from "../tmdb-modal";
import ImagePicker from "@/app/manage/components/image-picker";
import FilmPicker from "@/app/manage/components/film-picker";
import CrossImportModal from "@/app/manage/components/cross-import-modal";
import FilmBasicSection from "./film-basic-section";
import FilmMetaSections from "./film-meta-sections";
import FilmPlaySection from "./film-play-section";
import { useFilmDrawerImport } from "./use-film-drawer-import";
import {
  formatCategoryNodes,
  flattenCategoryNodes,
  isSourcePlayLine,
  resolveCategoryFields,
  renderDrawerRequiredMark,
  formatEpisodesToPlayLink,
  mergePlayLinesForSave,
  buildFilmDetailFormValues,
  buildCrossImportPayload,
} from "./utils";
import type { FilmImportSyncResp } from "@/app/manage/components/cross-import-modal/types";
import type { FilmDrawerProps, PlayLine } from "./types";
import styles from "./index.module.less";

export default function FilmDrawer({
  open,
  filmId,
  defaultCid,
  onClose,
  onSuccess,
  onRefreshList,
  onEditExistingFilm,
}: FilmDrawerProps) {
  const [form] = Form.useForm();
  const { message } = useAppMessage();
  const { canWrite } = useManagePermission();
  const { primary, refresh: refreshPrimary } = usePrimarySource();
  const primaryId = primary?.id || "";
  const previousPrimaryIdRef = useRef(primaryId);
  const tmdbEnabled = useTmdbEnabled();

  const [categoryTreeNodes, setCategoryTreeNodes] = useState<any[]>([]);
  const [categoryLoading, setCategoryLoading] = useState(false);
  const [fetching, setFetching] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [playLines, setPlayLines] = useState<PlayLine[]>([]);
  const [lineLinksMap, setLineLinksMap] = useState<Record<string, string>>({});
  const [lineNamesMap, setLineNamesMap] = useState<Record<string, string>>({});

  const [pickerOpen, setPickerOpen] = useState(false);
  const [tmdbModalOpen, setTmdbModalOpen] = useState(false);
  const [tmdbSnapshot, setTmdbSnapshot] = useState<Record<string, any> | null>(null);

  const loadedDetailRef = useRef<any>(null);
  const [loadedDetail, setLoadedDetail] = useState<any>(null);
  const [isManualFilm, setIsManualFilm] = useState(false);
  const [playOwnerSourceId, setPlayOwnerSourceId] = useState("");
  const [editAutoSync, setEditAutoSync] = useState(true);
  const [syncingOrigin, setSyncingOrigin] = useState(false);
  const allCategoryListRef = useRef<any[]>([]);
  const peerPreviewSeqRef = useRef(0);
  const peerPreviewSigRef = useRef("");
  const importOriginRef = useRef<{ sourceId: string; sourceMid: number } | null>(null);
  const playOwnerSourceIdRef = useRef("");
  playOwnerSourceIdRef.current = playOwnerSourceId;

  const refreshPeerLinesPreview = useCallback(
    async (override?: {
      mid?: number;
      sourceId?: string;
      importSourceId?: string;
      importSourceMid?: number;
      name?: string;
      dbId?: number;
      pid?: number;
      cName?: string;
      force?: boolean;
    }) => {
      const effectiveOwnerSourceId = String(
        override?.sourceId ?? playOwnerSourceIdRef.current ?? primaryId,
      ).trim();
      const mid = override?.mid !== undefined ? override.mid : Number(filmId) || 0;
      const importSourceId = String(
        override?.importSourceId ??
          (filmId
            ? loadedDetailRef.current?.importSourceId
            : importOriginRef.current?.sourceId) ??
          "",
      ).trim();
      const importSourceMid =
        override?.importSourceMid !== undefined
          ? override.importSourceMid
          : Number(
              filmId
                ? loadedDetailRef.current?.importSourceMid
                : importOriginRef.current?.sourceMid,
            ) || 0;
      const name = String(
        override?.name !== undefined ? override.name : form.getFieldValue("name") ?? "",
      ).trim();
      const dbId =
        override?.dbId !== undefined
          ? Number(override.dbId) || 0
          : Number(form.getFieldValue("dbId")) || 0;
      const pid =
        override?.pid !== undefined
          ? Number(override.pid) || 0
          : Number(form.getFieldValue("pid")) || 0;
      const cName = String(
        override?.cName !== undefined ? override.cName : form.getFieldValue("cName") ?? "",
      ).trim();

      const sig = JSON.stringify({
        mid,
        sourceId: effectiveOwnerSourceId,
        importSourceId,
        importSourceMid,
        name,
        dbId,
        pid,
        cName,
      });
      if (!override?.force && sig === peerPreviewSigRef.current) {
        return;
      }
      peerPreviewSigRef.current = sig;
      const seq = ++peerPreviewSeqRef.current;

      const replacePeerLines = (nextPeers: PlayLine[]) => {
        setPlayLines((prev) => {
          const ownerOnly = prev.filter(
            (l) => !effectiveOwnerSourceId || isSourcePlayLine(l, effectiveOwnerSourceId),
          );
          return [...ownerOnly, ...nextPeers];
        });
      };

      if (!name && dbId <= 0) {
        replacePeerLines([]);
        return;
      }
      try {
        const resp = await ApiGet<PlayLine[]>("/manage/film/peer-lines", {
          mid: mid || undefined,
          sourceId: effectiveOwnerSourceId || undefined,
          importSourceId: importSourceId || undefined,
          importSourceMid: importSourceMid || undefined,
          name: name || undefined,
          dbId: dbId || undefined,
          pid: pid || undefined,
          cName: cName || undefined,
        });
        if (seq !== peerPreviewSeqRef.current) return;
        if (resp.code === 0 && Array.isArray(resp.data)) {
          replacePeerLines(resp.data);
        } else {
          peerPreviewSigRef.current = "";
        }
      } catch {
        // 预览失败保持当前线路列表并回滚签名，允许后续同参数重试
        if (seq === peerPreviewSeqRef.current) {
          peerPreviewSigRef.current = "";
        }
      }
    },
    [filmId, form, primaryId],
  );

  const handleAfterImportPrefill = useCallback(
    (params: {
      sourceId: string;
      importSourceId: string;
      importSourceMid: number;
      name: string;
      dbId: number;
      pid: number;
      cName: string;
    }) => {
      importOriginRef.current = {
        sourceId: params.importSourceId,
        sourceMid: params.importSourceMid,
      };
      playOwnerSourceIdRef.current = params.sourceId;
      void refreshPeerLinesPreview({
        mid: 0,
        sourceId: params.sourceId,
        importSourceId: params.importSourceId,
        importSourceMid: params.importSourceMid,
        name: params.name,
        dbId: params.dbId,
        pid: params.pid,
        cName: params.cName,
        force: true,
      });
    },
    [refreshPeerLinesPreview],
  );

  const {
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
  } = useFilmDrawerImport({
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
    onAfterPrefill: handleAfterImportPrefill,
  });

  const watchedFollowPosterSource = Form.useWatch("followPosterSource", form);
  const watchedPicture = Form.useWatch("picture", form);

  const allCategoryList = useMemo(() => flattenCategoryNodes(categoryTreeNodes), [categoryTreeNodes]);
  allCategoryListRef.current = allCategoryList;
  const categoryTreeData = useMemo(() => {
    const base = formatCategoryNodes(categoryTreeNodes, true);
    if (!loadedDetail) return base;
    const cat = resolveCategoryFields(loadedDetail, allCategoryList);
    if (cat.cid && !allCategoryList.some((c) => Number(c.id) === Number(cat.cid))) {
      return [
        ...base,
        {
          title: `${cat.cName || `分类 #${cat.cid}`}（已隐藏）`,
          label: `${cat.cName || `分类 #${cat.cid}`}（已隐藏）`,
          value: Number(cat.cid),
          key: String(cat.cid),
        },
      ];
    }
    return base;
  }, [allCategoryList, categoryTreeNodes, loadedDetail]);

  const loadCategoryTree = useCallback(
    async () => {
      if (!primaryId) {
        setCategoryTreeNodes([]);
        return null;
      }
      setCategoryLoading(true);
      try {
        const resp = await ApiGet("/manage/film/search/options");
        if (resp.code === 0 && resp.data) {
          if (
            typeof resp.data.primarySourceId === "string" &&
            resp.data.primarySourceId !== primaryId
          ) {
            void refreshPrimary();
            return null;
          }
          const treeNodes = Array.isArray(resp.data.categoryTree) ? resp.data.categoryTree : [];
          setCategoryTreeNodes(treeNodes);
          const flatList = Array.isArray(resp.data.class) ? resp.data.class : flattenCategoryNodes(treeNodes);
          allCategoryListRef.current = flatList;
          return {
            primarySourceId: resp.data.primarySourceId || primaryId,
            allCategories: flatList,
          };
        }
      } catch (err: any) {
        message.error(err.message || "加载失败");
      } finally {
        setCategoryLoading(false);
      }
      return null;
    },
    [message, primaryId, refreshPrimary],
  );

  const populateForm = useCallback(
    (filmData: any, categoryList: any[], isManual = false) => {
      if (!filmData) return;
      const isCustom = filmData.isCustomPicture === true;
      const displayPic = String(filmData.picture || "").trim();
      const savedCustom = String(filmData.customPicture || "").trim();
      const customPic = isCustom ? savedCustom || displayPic : displayPic;
      const slidePic = filmData.customPictureSlide || filmData.pictureSlide || "";
      const cat = resolveCategoryFields(filmData, categoryList || allCategoryListRef.current);
      const allLines = Array.isArray(filmData.list) ? (filmData.list as PlayLine[]) : [];
      const fallbackSourceId = String(
        filmData.firstSourceId || filmData.sourceId || (isManual ? "manual" : ""),
      ).trim();
      const primaryLines = allLines.filter((line) => isSourcePlayLine(line, primaryId));
      let resolvedOwnerSourceId = primaryId;
      let lines = primaryLines;
      if (primaryLines.length === 0 && isManual) {
        if (fallbackSourceId) {
          const fallbackLines = allLines.filter((line) => isSourcePlayLine(line, fallbackSourceId));
          if (fallbackLines.length > 0) {
            lines = fallbackLines;
            resolvedOwnerSourceId = fallbackSourceId;
          }
        }
        if (lines.length === 0) {
          const manualLines = allLines.filter((line) => isSourcePlayLine(line, "manual"));
          if (manualLines.length > 0) {
            lines = manualLines;
            resolvedOwnerSourceId = "manual";
          }
        }
      }
      setPlayOwnerSourceId(resolvedOwnerSourceId);
      setPlayLines(allLines);
      const initialLinks: Record<string, string> = {};
      const initialNames: Record<string, string> = {};
      lines.forEach((l) => {
        const k = l.id || l.name;
        initialLinks[k] = formatEpisodesToPlayLink(l.linkList || []);
        initialNames[k] = l.rawName || l.name || l.id || "";
      });
      setLineLinksMap(initialLinks);
      setLineNamesMap(initialNames);
      const ownerLine = lines.find((l) => isSourcePlayLine(l, resolvedOwnerSourceId)) || lines[0];

      const formattedPlayLink =
        ownerLine && ownerLine.linkList && ownerLine.linkList.length > 0
          ? formatEpisodesToPlayLink(ownerLine.linkList)
          : "";

      const detailFormValues = {
        ...buildFilmDetailFormValues(
          filmData,
          cat,
          isCustom,
          customPic,
          slidePic,
          ownerLine,
          formattedPlayLink,
        ),
        sourceId: primaryId,
      };
      peerPreviewSigRef.current = JSON.stringify({
        mid: Number(filmData.id) || 0,
        sourceId: resolvedOwnerSourceId,
        importSourceId: String(filmData.importSourceId || "").trim(),
        importSourceMid: Number(filmData.importSourceMid) || 0,
        name: String(detailFormValues.name || "").trim(),
        dbId: Number(detailFormValues.dbId) || 0,
        pid: Number(detailFormValues.pid) || 0,
        cName: String(detailFormValues.cName || "").trim(),
      });
      form.setFieldsValue(detailFormValues);
    },
    [form, primaryId],
  );

  useEffect(() => {
    if (previousPrimaryIdRef.current !== primaryId) {
      if (open && previousPrimaryIdRef.current && form.isFieldsTouched()) {
        message.warning("主站已变更，未保存的影片编辑已重新加载");
      }
      previousPrimaryIdRef.current = primaryId;
    }
    if (!open) return;
    if (!primaryId) {
      setFetching(false);
      setCategoryTreeNodes([]);
      return;
    }
    let cancelled = false;
    peerPreviewSeqRef.current += 1;
    peerPreviewSigRef.current = "";
    importOriginRef.current = null;
    playOwnerSourceIdRef.current = "";
    setFetching(true);
    setTmdbSnapshot(null);
    resetImportState();

    if (filmId) {
      ApiGet("/manage/film/detail", { id: filmId })
        .then(async (resp) => {
          if (cancelled) return;
          if (resp.code === 0 && resp.data) {
            const filmData = resp.data.detail || resp.data;
            const manual = Boolean(resp.data.isManualFilm);
            setIsManualFilm(manual);
            setEditAutoSync(filmData.importAutoSync !== false);
            loadedDetailRef.current = filmData;
            setLoadedDetail(filmData);

            const optionsData = await loadCategoryTree();
            if (cancelled) return;
            const categoryList =
              optionsData?.allCategories || allCategoryListRef.current || [];
            populateForm(filmData, categoryList, manual);
          } else {
            message.error(resp.msg || "获取失败");
          }
        })
        .catch((err) => {
          if (!cancelled) message.error(err.message || "请求失败");
        })
        .finally(() => {
          if (!cancelled) setFetching(false);
        });
    } else {
      loadedDetailRef.current = null;
      setLoadedDetail(null);
      setIsManualFilm(true);
      setPlayOwnerSourceId(primaryId);
      setPlayLines([]);
      loadCategoryTree()
        .then((data) => {
          if (cancelled) return;
          const initialValues: Record<string, any> = {
            sourceId: primaryId,
            followPosterSource: false,
            dbId: 0,
            hits: 0,
          };
          if (defaultCid && data?.allCategories) {
            const matched = data.allCategories.find((c: any) => Number(c.id) === defaultCid);
            if (matched) {
              initialValues.cid = Number(matched.id);
              initialValues.pid = Number(matched.pid <= 0 ? matched.id : matched.pid);
              initialValues.cName = matched.name;
            }
          }
          form.setFieldsValue(initialValues);
        })
        .finally(() => {
          if (!cancelled) setFetching(false);
        });
    }

    return () => {
      cancelled = true;
    };
  }, [open, filmId, primaryId, defaultCid, form, loadCategoryTree, message, populateForm, resetImportState]);

  const handleClassChange = (value?: number) => {
    if (!value) {
      form.setFieldsValue({ cid: undefined, pid: 0, cName: "" });
      void refreshPeerLinesPreview({ pid: 0, cName: "" });
      return;
    }
    const selected = allCategoryList.find((c) => Number(c.id) === Number(value));
    if (selected) {
      const nextPid = Number(selected.pid <= 0 ? selected.id : selected.pid);
      const nextCName = selected.name;
      form.setFieldsValue({
        cid: Number(selected.id),
        pid: nextPid,
        cName: nextCName,
      });
      void refreshPeerLinesPreview({ pid: nextPid, cName: nextCName });
    }
  };

  const handleTmdbPrefill = (data: Record<string, unknown>, fields?: string[]) => {
    setTmdbSnapshot((prev) => prev || form.getFieldsValue(true));
    const shouldFill = (name: string, ...aliases: string[]) =>
      !fields?.length || [name, ...aliases].some((key) => fields.includes(key));

    const updates: Record<string, unknown> = {};
    if (shouldFill("poster", "picture") && data.picture) {
      updates.picture = data.picture;
      updates.followPosterSource = false;
    }
    if (shouldFill("backdrop", "pictureSlide") && data.pictureSlide) {
      updates.pictureSlide = data.pictureSlide;
    }
    const textFields: [string, string[], unknown][] = [
      ["name", ["name", "title"], data.name],
      ["subTitle", ["subTitle", "originalTitle"], data.subTitle || data.originalTitle],
      ["releaseDate", ["releaseDate"], data.releaseDate],
      ["year", ["year"], data.year ? String(data.year) : undefined],
      ["dbScore", ["score", "dbScore"], data.dbScore],
      ["area", ["area", "country"], data.area],
      ["language", ["lang", "language"], data.language || data.lang],
      ["director", ["director"], data.director],
      ["actor", ["actor"], data.actor],
      ["writer", ["writer"], data.writer],
      ["classTag", ["classTag", "genres"], data.classTag],
      ["content", ["content", "overview"], data.content || data.overview],
    ];
    for (const [key, aliases, val] of textFields) {
      if (val && shouldFill(key, ...aliases)) {
        updates[key] = val;
      }
    }
    form.setFieldsValue(updates);
    if (updates.name !== undefined) {
      void refreshPeerLinesPreview({ name: String(updates.name || "") });
    }
    message.success("预填完成");
  };

  const handleUndoTmdb = () => {
    if (!tmdbSnapshot) return;
    form.setFieldsValue(tmdbSnapshot);
    setTmdbSnapshot(null);
    void refreshPeerLinesPreview({
      name: String(tmdbSnapshot.name ?? ""),
      dbId: Number(tmdbSnapshot.dbId) || 0,
    });
    message.info("已撤销");
  };

  const customUpload = async (options: any) => {
    const { file, onSuccess, onError } = options;
    if (!isAllowedImageFile(file)) {
      message.error("格式不支持");
      onError?.(new Error("格式不支持"));
      return;
    }
    const formData = new FormData();
    formData.append("file", file);
    try {
      const resp = await ApiPost("/manage/file/upload", formData);
      if (resp.code === 0) {
        message.success(resp.msg || "上传成功");
        form.setFieldValue("picture", resp.data);
        onSuccess?.(resp.data);
      } else {
        message.error(resp.msg || "上传失败");
        onError?.(new Error(resp.msg));
      }
    } catch (err: any) {
      message.error(err.message || "上传失败");
      onError?.(err);
    }
  };

  const onFinish = async (values: any) => {
    setSubmitting(true);
    try {
      const isCustom = !values.followPosterSource;
      const customPic = isCustom ? (values.picture || "").trim() : "";
      const sourcePic = loadedDetailRef.current?.picture || "";
      const customSlide = isCustom
        ? (values.pictureSlide || loadedDetailRef.current?.customPictureSlide || "").trim()
        : "";
      const primarySourceId = String(primaryId || "").trim();
      const effectiveOwnerSourceId = String(playOwnerSourceId || primarySourceId).trim();
      const fallbackSourceId = String(
        loadedDetailRef.current?.firstSourceId ||
          loadedDetailRef.current?.sourceId ||
          (isManualFilm ? "manual" : ""),
      ).trim();
      const directOwnerLines = playLines.filter(
        (l) => !effectiveOwnerSourceId || isSourcePlayLine(l, effectiveOwnerSourceId),
      );
      const ownerLines =
        directOwnerLines.length > 0 || !isManualFilm || !fallbackSourceId
          ? directOwnerLines
          : playLines.filter((l) => isSourcePlayLine(l, fallbackSourceId));

      if (!filmId && importOrigin) {
        const importPayload = buildCrossImportPayload({
          primaryId,
          sourceId: importOrigin.sourceId,
          sourceMid: importOrigin.sourceMid,
          syncLineNames: importOrigin.syncLineNames,
          originLineNameById: importOrigin.originLineNameById,
          autoSync: importAutoSync,
          forceCreate: importForceCreate,
          values,
          sourcePic,
          sourceSlide: String(loadedDetailRef.current?.pictureSlide || ""),
          ownerLines,
          lineLinksMap,
          lineNamesMap,
        });
        if (!importPayload) {
          message.error("请至少输入一条有效播放地址");
          return;
        }
        const resp = await ApiPost("/manage/film/import", importPayload);
        if (resp.code === 0) {
          message.success("导入成功");
          onSuccess();
          onClose();
        } else if (resp.code === API_PRIMARY_MISMATCH) {
          message.warning(resp.msg || "主站已变更，请刷新后重试");
          void refreshPrimary();
        } else {
          message.error(resp.msg || "导入失败");
        }
        return;
      }

      const { playLink, playForm, ...restValues } = values;
      const payload: Record<string, any> = {
        ...restValues,
        sourceId: primaryId,
        language: restValues.language || "",
        id: filmId ? Number(filmId) : 0,
        dbId: Number(restValues.dbId) || 0,
        hits: Number(restValues.hits) || 0,
        isCustomPicture: isCustom,
        customPicture: customPic,
        picture: isCustom ? (sourcePic || customPic) : (sourcePic || customPic),
        customPictureSlide: customSlide,
        ...(filmId && loadedDetailRef.current?.importSourceId ? { importAutoSync: editAutoSync } : {}),
      };

      const isImportAutoLocked = Boolean(filmId && loadedDetailRef.current?.importSourceId && editAutoSync);
      if ((!filmId || isManualFilm) && !isImportAutoLocked) {
        const mergedPlay = mergePlayLinesForSave(ownerLines, lineLinksMap, values.playLink, playForm, lineNamesMap);
        if (!String(mergedPlay.playLink || "").trim()) {
          message.error("请至少输入一条有效播放地址");
          setSubmitting(false);
          return;
        }
        Object.assign(payload, mergedPlay);
        if (filmId) {
          payload.manualLinesUpdate = true;
        }
      }
      const resp = await ApiPost("/manage/film/save", payload);
      if (resp.code === 0) {
        message.success(filmId ? "更新成功" : "添加成功");
        onSuccess();
        onClose();
      } else if (resp.code === API_PRIMARY_MISMATCH) {
        message.warning(resp.msg || "主站已变更，请刷新后重试");
        void refreshPrimary();
      } else {
        message.error(resp.msg || "保存失败");
      }
    } finally {
      setSubmitting(false);
    }
  };
  const handleSyncFromOrigin = useCallback(async () => {
    if (!filmId || !primaryId || syncingOrigin) return;
    setSyncingOrigin(true);
    try {
      const resp = await ApiPost<FilmImportSyncResp>("/manage/film/import/sync", {
        expectedPrimaryId: primaryId,
        mid: Number(filmId),
        refreshOrigin: true,
      });
      if (resp.code === API_PRIMARY_MISMATCH) {
        message.warning(resp.msg || "主站已变更，请刷新后重试");
        void refreshPrimary();
        return;
      }
      if (resp.code !== 0 || !resp.data) {
        message.error(resp.msg || "同步失败");
        return;
      }
      const detailResp = await ApiGet("/manage/film/detail", { id: filmId });
      if (detailResp.code === 0 && detailResp.data) {
        const filmData = detailResp.data.detail || detailResp.data;
        const manual = Boolean(detailResp.data.isManualFilm);
        peerPreviewSeqRef.current += 1;
        setIsManualFilm(manual);
        setEditAutoSync(filmData.importAutoSync !== false);
        loadedDetailRef.current = filmData;
        setLoadedDetail(filmData);
        populateForm(filmData, allCategoryListRef.current || [], manual);
      }
      if (resp.data.linesUpdated) {
        onRefreshList?.();
      }
      message.success(resp.data.linesUpdated ? "已同步最新线路" : "线路已是最新");
    } catch (err: any) {
      message.error(err?.message || "同步失败");
    } finally {
      setSyncingOrigin(false);
    }
  }, [filmId, message, onRefreshList, populateForm, primaryId, refreshPrimary, syncingOrigin]);

  const restorePlayLinesState = useCallback(
    (nameOverrides?: Record<string, string>) => {
      const effectiveOwnerSourceId = String(playOwnerSourceId || primaryId).trim();
      const ownerLines = playLines.filter(
        (l) => !effectiveOwnerSourceId || isSourcePlayLine(l, effectiveOwnerSourceId),
      );
      const restoredLinks: Record<string, string> = {};
      const restoredNames: Record<string, string> = {};
      ownerLines.forEach((l) => {
        const k = l.id || l.name;
        restoredLinks[k] = formatEpisodesToPlayLink(l.linkList || []);
        restoredNames[k] = nameOverrides?.[k] || l.rawName || l.name || l.id || "";
      });
      setLineLinksMap(restoredLinks);
      setLineNamesMap(restoredNames);
      const firstLine = ownerLines[0];
      if (firstLine) {
        const firstKey = firstLine.id || firstLine.name;
        form.setFieldsValue({
          playLink: restoredLinks[firstKey] || "",
          playForm: restoredNames[firstKey] || "",
        });
      }
    },
    [form, playLines, playOwnerSourceId, primaryId],
  );

  const handleEditAutoSyncChange = useCallback(
    (checked: boolean) => {
      setEditAutoSync(checked);
      if (checked) {
        restorePlayLinesState();
      }
    },
    [restorePlayLinesState],
  );

  const handleImportAutoSyncChange = useCallback(
    (checked: boolean) => {
      setImportAutoSync(checked);
      if (checked) {
        restorePlayLinesState(importOrigin?.originLineNameById);
      }
    },
    [importOrigin?.originLineNameById, restorePlayLinesState, setImportAutoSync],
  );

  const handleAfterClose = () => {
    peerPreviewSeqRef.current += 1;
    peerPreviewSigRef.current = "";
    importOriginRef.current = null;
    playOwnerSourceIdRef.current = "";
    form.resetFields();
    setTmdbSnapshot(null);
    setLoadedDetail(null);
    setIsManualFilm(false);
    setEditAutoSync(true);
    setSyncingOrigin(false);
    setPlayOwnerSourceId("");
    setPlayLines([]);
    setLineLinksMap({});
    setLineNamesMap({});
    loadedDetailRef.current = null;
    setPickerOpen(false);
    setTmdbModalOpen(false);
    resetImportState();
  };
  return (
    <>
      <Drawer
        open={open}
        onClose={() => {
          if (!submitting) onClose();
        }}
        size={800}
        destroyOnClose
        afterOpenChange={(visible) => {
          if (!visible) handleAfterClose();
        }}
        title={
          <Space size={10} align="center">
            <VideoCameraOutlined style={{ color: "var(--ant-color-primary)", fontSize: 18 }} />
            <span style={{ fontSize: 16, fontWeight: 600 }}>{filmId ? "编辑影片" : "新增影片"}</span>
            {filmId ? (
              <Tag color="purple" style={{ borderRadius: 4, margin: 0, fontWeight: 600 }}>
                MID: #{filmId}
              </Tag>
            ) : importOrigin ? (
              <Tag color="cyan" style={{ borderRadius: 4, margin: 0 }}>
                导入：{importOrigin.sourceName}
              </Tag>
            ) : null}
          </Space>
        }
        extra={
          <Space>
            {!filmId ? (
              <Button
                icon={<ImportOutlined />}
                disabled={!canWrite || !primaryId || submitting}
                onClick={() => setImportPickerOpen(true)}
              >
                从采集站导入
              </Button>
            ) : null}
            <Button onClick={onClose} disabled={submitting}>
              取消
            </Button>
            <Button
              type="primary"
              loading={submitting}
              disabled={!canWrite}
              onClick={() => form.submit()}
            >
              {filmId ? "保存" : "创建"}
            </Button>
          </Space>
        }
      >
        {fetching ? (
          <div className={styles.loadingWrap}>
            <Spin size="large" />
          </div>
        ) : (
          <Form
            form={form}
            layout="vertical"
            onFinish={onFinish}
            requiredMark={renderDrawerRequiredMark}
            initialValues={{
              sourceId: primaryId || undefined,
              dbId: 0,
              hits: 0,
              followPosterSource: Boolean(filmId),
            }}
          >
            <Form.Item name="pid" hidden>
              <Input />
            </Form.Item>
            <Form.Item name="cName" hidden>
              <Input />
            </Form.Item>
            <Form.Item name="pictureSlide" hidden>
              <Input />
            </Form.Item>

            <div className={styles.drawerStack}>
    <FilmBasicSection
                form={form}
                categoryTreeData={categoryTreeData}
                categoryLoading={categoryLoading}
                tmdbEnabled={tmdbEnabled}
                tmdbSnapshot={tmdbSnapshot}
                canWrite={canWrite}
                watchedPicture={watchedPicture}
                watchedFollowPosterSource={watchedFollowPosterSource}
                loadedDetail={loadedDetail}
                onOpenTmdb={() => setTmdbModalOpen(true)}
                onUndoTmdb={handleUndoTmdb}
                onOpenPicker={() => setPickerOpen(true)}
                onCustomUpload={customUpload}
                onClassChange={handleClassChange}
                onMatchFieldBlur={() => void refreshPeerLinesPreview()}
              />

              <FilmMetaSections onMatchFieldBlur={() => void refreshPeerLinesPreview()} />

              <FilmPlaySection
                lines={playLines}
                filmId={filmId}
                editable={!filmId || isManualFilm}
                ownerSourceId={playOwnerSourceId || primaryId}
                lineLinks={lineLinksMap}
                lineNames={lineNamesMap}
                onLineLinkChange={(lineKey, newLink) => {
                  setLineLinksMap((prev) => ({ ...prev, [lineKey]: newLink }));
                  if (!filmId && importOrigin && importAutoSync) {
                    setImportAutoSync(false);
                  } else if (filmId && loadedDetail?.importSourceId && editAutoSync) {
                    setEditAutoSync(false);
                  }
                }}
                onLineNameChange={(lineKey, newName) => {
                  setLineNamesMap((prev) => ({ ...prev, [lineKey]: newName }));
                  if (!filmId && importOrigin && importAutoSync) {
                    setImportAutoSync(false);
                  } else if (filmId && loadedDetail?.importSourceId && editAutoSync) {
                    setEditAutoSync(false);
                  }
                }}
                importSyncControl={
                  filmId && loadedDetail?.importSourceId
                    ? {
                        sourceName: loadedDetail.importSourceName || loadedDetail.importSourceId,
                        sourceAvailable: Boolean(loadedDetail.importSourceAvailable),
                        autoSync: editAutoSync,
                        canWrite,
                        syncing: syncingOrigin,
                        onAutoSyncChange: handleEditAutoSyncChange,
                        onManualSync: () => void handleSyncFromOrigin(),
                      }
                    : !filmId && importOrigin
                    ? {
                        sourceName: importOrigin.sourceName || importOrigin.sourceId,
                        sourceAvailable: true,
                        autoSync: importAutoSync,
                        canWrite,
                        onAutoSyncChange: handleImportAutoSyncChange,
                      }
                    : undefined
                }
              />
            </div>
          </Form>
        )}
      </Drawer>

      <ImagePicker
        open={pickerOpen}
        onCancel={() => setPickerOpen(false)}
        onSelect={(link) => {
          form.setFieldValue("picture", link);
          setPickerOpen(false);
        }}
      />

      <TmdbModal
        open={tmdbModalOpen}
        initialName={form.getFieldValue("name")}
        onClose={() => setTmdbModalOpen(false)}
        onPrefill={handleTmdbPrefill}
      />

      <FilmPicker
        open={importPickerOpen}
        title="从采集站导入影片"
        allowSourceSwitch
        excludeSourceId={primaryId}
        targetSourceId={primaryId}
        onCancel={() => {
          if (!importModalOpen) {
            setImportPickerOpen(false);
          }
        }}
        onSelect={(film) => void handleSelectCrossFilm(film)}
      />

      <CrossImportModal
        open={importModalOpen}
        loading={importLoading}
        preview={importPreview}
        onCancel={() => setImportModalOpen(false)}
        onConfirmPrefill={handleConfirmPrefillImport}
        onUseDuplicate={handleUseDuplicate}
      />
    </>
  );
}
