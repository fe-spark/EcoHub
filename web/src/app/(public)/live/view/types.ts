import type { LiveProbeStream } from "./useLiveProbe";

export interface LiveChannelItem {
  key: string;
  groupName: string;
  name: string;
  logo: string;
  tvgId: string;
  tvgName?: string;
  streams: LiveProbeStream[];
}

export interface LiveGroupItem {
  name: string;
  count: number;
}

export interface LiveChannelsData {
  groups: LiveGroupItem[];
  channels: LiveChannelItem[];
  total: number;
  totalChannels: number;
  page: number;
  pageSize: number;
  hasMore: boolean;
}

export interface LiveEpgProgram {
  start: number;
  end: number;
  title: string;
  desc?: string;
}

export interface LiveEpgNow {
  current?: LiveEpgProgram;
  next?: LiveEpgProgram;
  progress: number;
}

export interface LiveEpgChannelData {
  key: string;
  date: string;
  programs: LiveEpgProgram[];
}
