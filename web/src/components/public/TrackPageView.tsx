"use client";

import { useEffect } from "react";
import { onAnalyticsReady } from "@/lib/telemetry";
import { trackPageView } from "@/lib/track-page-view";

export default function TrackPageView({
  action,
  resource,
  source = "web",
  collectSource,
  path,
  resourceTitle,
  resourcePoster,
  resourceCat,
}: {
  action: "browse" | "search" | "play" | "classify";
  resource?: string;
  source?: string;
  collectSource?: string;
  path?: string;
  resourceTitle?: string;
  resourcePoster?: string;
  resourceCat?: string;
}) {
  useEffect(() => {
    const report = () => {
      trackPageView({
        action,
        resource,
        source,
        collect_source: collectSource,
        path,
        resource_title: resourceTitle,
        resource_poster: resourcePoster,
        resource_cat: resourceCat,
      });
    };
    return onAnalyticsReady(report);
  }, [action, resource, source, collectSource, path, resourceTitle, resourcePoster, resourceCat]);
  return null;
}
