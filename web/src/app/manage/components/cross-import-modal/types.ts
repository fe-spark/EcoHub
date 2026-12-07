export interface CrossSourcePaging {
  mode?: "ranked" | "stream";
  current: number;
  pageSize: number;
  total?: number;
  pageCount?: number;
  hasMore?: boolean;
  nextCursor?: number;
}

export interface FilmImportLine {
  groupIndex: number;
  groupName: string;
  episodeCount: number;
  lastEpisode: string;
  links: Array<{ episode: string; link: string }>;
}

export interface FilmImportDuplicate {
  mid: number;
  name: string;
  year: number;
  cName: string;
  remarks: string;
  matchLevel: "exact" | "conflict";
  visible: boolean;
}

export interface FilmImportPreviewDetail {
  name: string;
  subTitle: string;
  year: string;
  area: string;
  language: string;
  remarks: string;
  state: string;
  dbId: number;
  dbScore: string;
  hits: number;
  classTag: string;
  releaseDate: string;
  initial: string;
  director: string;
  actor: string;
  writer: string;
  picture: string;
  pictureSlide: string;
  blurb: string;
  content: string;
  sourceCategoryName: string;
}

export interface FilmImportPreviewResp {
  sourceId: string;
  sourceName: string;
  sourceMid: number;
  targetSourceId: string;
  detail: FilmImportPreviewDetail;
  lines: FilmImportLine[];
  suggestedCid?: number;
  duplicates: FilmImportDuplicate[];
}

export interface FilmImportOverrides {
  name?: string;
  subTitle?: string;
  year?: string;
  area?: string;
  language?: string;
  remarks?: string;
  state?: string;
  dbId?: number;
  dbScore?: string;
  hits?: number;
  classTag?: string;
  director?: string;
  actor?: string;
  writer?: string;
  releaseDate?: string;
  initial?: string;
  blurb?: string;
  content?: string;
  picture?: string;
  pictureSlide?: string;
  customPicture?: string;
  customPictureSlide?: string;
  isCustomPicture?: boolean;
}

export interface FilmImportReq {
  expectedPrimaryId: string;
  sourceId: string;
  sourceMid: number;
  selectedGroupIndices?: number[];
  customLines?: Array<{
    name: string;
    links: Array<{ episode: string; link: string }>;
  }>;
  syncLineNames?: string[];
  autoSync?: boolean;
  cid: number;
  pid: number;
  cName?: string;
  overrides?: FilmImportOverrides;
  forceCreate?: boolean;
}

export interface FilmImportResp {
  imported: boolean;
  mid: number;
  reused: boolean;
}

export interface FilmImportSyncReq {
  expectedPrimaryId: string;
  mid: number;
  refreshOrigin?: boolean;
  selectedGroupNames?: string[];
}

export interface FilmImportSyncResp {
  mid: number;
  synced: boolean;
  linesUpdated: boolean;
  remarks: string;
  lineCount: number;
}
