export type SubscriptionMode = "legacy" | "account" | "disabled";

export type SubscriptionModeConfig = {
  subscriptionMode?: SubscriptionMode;
  subscriptionsDisabled?: boolean;
  subscriptionsRequireAccount?: boolean;
};

export function resolveSubscriptionMode(config?: SubscriptionModeConfig | null): SubscriptionMode {
  if (config?.subscriptionMode) return config.subscriptionMode;
  if (config?.subscriptionsDisabled) return "disabled";
  return config?.subscriptionsRequireAccount ? "account" : "legacy";
}
