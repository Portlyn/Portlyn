/** The known name in a service name, image or hostname. Short ones have to be a word of their own. */
export function knownName(known: string[], hint: string | undefined) {
  const words = (hint || "").toLowerCase().split(/[^a-z0-9]+/).filter(Boolean);
  const joined = words.join("");
  return known.find((candidate) => joined === candidate || (candidate.length > 3 && joined.includes(candidate)) || words.includes(candidate));
}
