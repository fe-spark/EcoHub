export interface ProxyModulesValues {
  spider: boolean;
  tmdb: boolean;
  notify: boolean;
  upgrade: boolean;
  danmaku: boolean;
  hlsFilter: boolean;
  sentry: boolean;
  umami: boolean;
  live: boolean;
}

export interface ProxyConfigValues {
  enabled: boolean;
  proxyUrl: string;
  modules: ProxyModulesValues;
}

export interface ProxyConfigResponse extends ProxyConfigValues {
  hasAuth?: boolean;
}
