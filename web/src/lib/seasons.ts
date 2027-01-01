// The season where the browser is, for the choice that follows it. The northern seasons begin on the first of
// December, March, June and September; south of the equator they are the other way round.

/** The palette of each season, from December on in the north, three months each. */
const SEASONS = ['iris', 'fern', 'lagoon', 'lichen'] as const

/** Time zones of the south, by name or by the start of it. One that is not here counts as northern. */
const SOUTH = [
  'Australia/', 'Antarctica/', 'America/Argentina/', 'America/Buenos_Aires', 'America/Cordoba', 'America/Catamarca', 'America/Jujuy',
  'America/Mendoza', 'America/Montevideo', 'America/Santiago', 'America/Punta_Arenas', 'America/Asuncion', 'America/La_Paz', 'America/Lima',
  'America/Sao_Paulo', 'America/Bahia', 'America/Campo_Grande', 'America/Cuiaba', 'America/Recife', 'Atlantic/Stanley',
  'Africa/Johannesburg', 'Africa/Maputo', 'Africa/Harare', 'Africa/Windhoek', 'Africa/Gaborone', 'Africa/Maseru', 'Africa/Mbabane',
  'Africa/Lusaka', 'Africa/Blantyre', 'Africa/Lubumbashi', 'Africa/Luanda', 'Indian/Antananarivo', 'Indian/Mauritius', 'Indian/Reunion',
  'Pacific/Auckland', 'Pacific/Chatham', 'Pacific/Fiji', 'Pacific/Tongatapu', 'Pacific/Apia', 'Pacific/Rarotonga', 'Pacific/Tahiti',
  'Pacific/Noumea', 'Pacific/Efate', 'Pacific/Guadalcanal', 'Pacific/Port_Moresby',
]

const browserZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone

export function seasonPalette(now = new Date(), zone: string | undefined = browserZone()) {
  const isSouth = !!zone && SOUTH.some((south) => (south.endsWith('/') ? zone.startsWith(south) : zone === south))
  return SEASONS[(Math.floor(((now.getMonth() + 1) % 12) / 3) + (isSouth ? 2 : 0)) % 4]
}
