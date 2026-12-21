export const AUTH_CHANGE_KEY = "ecohub:auth-change";

// Notify other tabs without sharing account data or credentials.
export function notifyAuthChange() {
  try {
    localStorage.setItem(AUTH_CHANGE_KEY, String(Date.now()));
  } catch {
    // Tabs also revalidate on focus when storage is unavailable.
  }
}
