/**
 * Maps in the community map viewer (https://tunguso4ka.github.io/map-viewer/),
 * by a word that the planet's name contains. The value is the viewer's key.
 */
const MAPS: [word: string, key: string][] = [
  ["Solaris", "Solaris"],
  ["Shiva", "Shiva"],
  ["Fiorina", "Fiorina"],
  ["LV-624", "LV624"],
  ["Trijent", "Trijent"],
  ["Varadero", "Varadero"],
  ["Chance", "Chances"],
  ["Kutjevo", "Kutjevo"],
  ["Hybrisa", "Hybrisa"],
  ["Sorokyne", "Sorokyne"],
  ["Bosenmori", "Bosenmori"],
  ["Nereid", "Nereid"],
  ["Corsat", "Corsat"],
  ["Whiskey", "Whiskey"],
  ["Arctic Valley", "ArcticValley"],
];

/** Address of the planet's map in the viewer, if the viewer has one. */
export function mapUrl(planet: string): string | null {
  const hit = MAPS.find(([word]) => planet.includes(word));
  return hit ? `https://tunguso4ka.github.io/map-viewer/?map=${hit[1]}` : null;
}

/** A planet's name, opening its map in a new tab when the map viewer has one. */
export function PlanetLink({ planet }: { planet: string }) {
  const url = mapUrl(planet);
  if (!url) return <>{planet}</>;
  return (
    <a href={url} target="_blank" rel="noreferrer" className="map-link" title={`Open the map of ${planet} in a new tab`}>
      {planet}
      <span aria-hidden="true"> ↗</span>
    </a>
  );
}
