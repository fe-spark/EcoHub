"use client";

import React, { Suspense, useCallback, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { FireOutlined, PictureOutlined } from "@ant-design/icons";

import { useAppMessage } from "@/lib/useAppMessage";
import ManagePageHeader from "@/app/manage/components/page-header";
import {
  ContentNonPrimaryAlert,
  ContentSourceSelect,
} from "@/app/manage/components/content-shell";
import BannersTabView from "./banners-tab-view";
import RecommendManager from "./recommend-manager";
import { useHomeSource } from "./use-home-source";
import tabStyles from "./home-tabs.module.less";

type HomeManageTab = "banners" | "recommends";

const HOME_MANAGE_TABS: { key: HomeManageTab; label: string; icon: React.ReactNode }[] = [
  { key: "banners", label: "首页轮播", icon: <PictureOutlined /> },
  { key: "recommends", label: "首页推荐", icon: <FireOutlined /> },
];

function HomeManageBody() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { message, modal } = useAppMessage();
  const currentTab: HomeManageTab =
    searchParams.get("tab") === "recommends" ? "recommends" : "banners";

  const [bannerDirty, setBannerDirty] = useState(false);
  const [bannerBusy, setBannerBusy] = useState(false);
  const [recommendDirty, setRecommendDirty] = useState(false);
  const [recommendBusy, setRecommendBusy] = useState(false);
  const [resetSignal, setResetSignal] = useState(0);

  const activeDirty = currentTab === "recommends" ? recommendDirty : bannerDirty;
  const activeBusy = currentTab === "recommends" ? recommendBusy : bannerBusy;

  const {
    sources,
    sourceId,
    primaryId,
    primaryName,
    primaryLoading,
    syncSources,
    handleSourceChange,
  } = useHomeSource({
    activeDirty,
    activeBusy,
    onPrimaryFollow: (hadPending) => {
      setResetSignal((n) => n + 1);
      if (hadPending) {
        message.warning("主站已变更，未保存的调整已重置");
      }
    },
  });

  const replaceTabQuery = useCallback(
    (tab: HomeManageTab) => {
      if (tab === currentTab) return;
      const doSwitch = () => {
        setBannerDirty(false);
        setRecommendDirty(false);
        const params = new URLSearchParams(searchParams.toString());
        params.set("tab", tab);
        const qs = params.toString();
        router.replace(qs ? `/manage/banners?${qs}` : "/manage/banners");
      };
      if (!activeDirty) {
        doSwitch();
        return;
      }
      modal.confirm({
        title: "切换标签页？",
        content: "当前调整还没保存，切换后会丢掉这次修改。",
        okText: "切换",
        cancelText: "留下",
        onOk: doSwitch,
      });
    },
    [activeDirty, currentTab, modal, router, searchParams],
  );

  return (
    <div className={tabStyles.page}>
      <ManagePageHeader
        className={tabStyles.pageHeader}
        title="首页编排"
        description="统一管理首页轮播与首页推荐板块内容。"
        actions={
          <ContentSourceSelect
            sources={sources}
            sourceId={sourceId}
            primaryId={primaryId}
            disabled={activeBusy}
            onChange={handleSourceChange}
          />
        }
      />

      <ContentNonPrimaryAlert
        sources={sources}
        sourceId={sourceId}
        primaryId={primaryId}
        primaryName={primaryName}
        scopeLabel="首页轮播与推荐"
        disabled={activeBusy}
        onSwitchToPrimary={handleSourceChange}
      />

      <div className={tabStyles.tabBar} role="tablist" aria-label="首页管理分类">
        {HOME_MANAGE_TABS.map((tab) => {
          const active = currentTab === tab.key;
          return (
            <button
              key={tab.key}
              type="button"
              role="tab"
              aria-selected={active}
              className={`${tabStyles.tabItem} ${active ? tabStyles.tabItemActive : ""}`}
              onClick={() => replaceTabQuery(tab.key)}
            >
              <span className={tabStyles.tabIcon}>{tab.icon}</span>
              <span>{tab.label}</span>
            </button>
          );
        })}
      </div>

      <div className={tabStyles.tabContent} role="tabpanel">
        {currentTab === "recommends" ? (
          <div className={tabStyles.tabPaneEmbedded}>
            <RecommendManager
              sourceId={sourceId}
              primaryLoading={primaryLoading}
              onSourcesSync={syncSources}
              onDirtyChange={setRecommendDirty}
              onBusyChange={setRecommendBusy}
            />
          </div>
        ) : (
          <div className={tabStyles.tabPaneScrollable}>
            <BannersTabView
              targetSourceId={sourceId}
              primaryId={primaryId}
              primaryLoading={primaryLoading}
              onSourcesSync={syncSources}
              onDirtyChange={setBannerDirty}
              onBusyChange={setBannerBusy}
              resetSignal={resetSignal}
            />
          </div>
        )}
      </div>
    </div>
  );
}

export default function BannersPageView() {
  return (
    <Suspense fallback={null}>
      <HomeManageBody />
    </Suspense>
  );
}
