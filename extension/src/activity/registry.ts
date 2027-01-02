// The activity readers. Each is independent of the offers adapters: an
// issuer can have either, both or neither.
import { spec as chase } from "./chase";
import { spec as usbank } from "./usbank";
import { activityMatches, type ActivitySpec } from "./engine";

export const activitySpecs: readonly ActivitySpec[] = [chase, usbank];

/** The reader whose activity page this is, or null. Only the URL is looked at. */
export function findActivity(url: URL, list: readonly ActivitySpec[] = activitySpecs): ActivitySpec | null {
  return list.find((s) => activityMatches(s, url)) ?? null;
}
