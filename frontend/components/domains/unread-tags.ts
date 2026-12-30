/** A tags field keeps an entry it could not read to itself, only its input shows that. */
export function hasUnreadTags(formID: string) {
  return document.getElementById(formID)?.querySelector('input[aria-invalid="true"]') != null;
}
