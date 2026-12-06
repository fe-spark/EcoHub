"use client";

import React, { createContext, useContext, useMemo, useState } from "react";

export interface PublicCategoryNavItem {
  id: string | number;
  name: string;
}

interface PublicCategoryContextValue {
  navList: PublicCategoryNavItem[];
  activeCategoryOverridePid: string | null;
  setActiveCategoryOverridePid: (pid: string | null) => void;
}

const PublicCategoryContext = createContext<PublicCategoryContextValue>({
  navList: [],
  activeCategoryOverridePid: null,
  setActiveCategoryOverridePid: () => {},
});

/**
 * 共享前台一级分类列表与播放页大类高亮状态，让播放页与 Header 保持层级联动。
 */
export function PublicCategoryProvider({
  navList,
  children,
}: {
  navList: PublicCategoryNavItem[];
  children: React.ReactNode;
}) {
  const [activeCategoryOverridePid, setActiveCategoryOverridePid] = useState<string | null>(null);

  const value = useMemo(
    () => ({
      navList,
      activeCategoryOverridePid,
      setActiveCategoryOverridePid,
    }),
    [navList, activeCategoryOverridePid],
  );

  return (
    <PublicCategoryContext.Provider value={value}>
      {children}
    </PublicCategoryContext.Provider>
  );
}

export function usePublicCategories() {
  return useContext(PublicCategoryContext);
}
