import { apiFetch } from "@/lib/api";
import { limitFields, type Limits, type Place, refusalText, sameLimits } from "@/lib/limits";

export interface OwnRefusal {
  title: string;
  text: string;
  confirm: string;
}

/** What to confirm when new limits would refuse the person who saves them. */
export async function ownRefusal(before: Limits, after: Limits): Promise<OwnRefusal | null> {
  if (sameLimits(before, after)) return null;
  const answer = await apiFetch<Place & { ip: string; refused?: string }>("/api/v1/geo/check", {
    method: "POST",
    body: JSON.stringify(limitFields(after))
  }).catch(() => null);
  const reason = answer?.refused && refusalText({ ...answer, reason: answer.refused });
  if (!answer || !reason) return null;
  if (answer.refused === "no_country_database") {
    return { title: "Nobody will get in", text: "The country database is not loaded.", confirm: "Save anyway" };
  }
  return {
    title: "You will not get in yourself",
    text: `Your address is ${answer.ip}, and ${reason}.`,
    confirm: "Save anyway"
  };
}
