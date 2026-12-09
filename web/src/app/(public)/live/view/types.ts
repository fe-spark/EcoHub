import type { LiveProbeStream } from "./useLiveProbe";

export interface LiveChannelItem {
  key: string;
  groupName: string;
  name: string;
  logo: string;
  tvgId: string;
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
