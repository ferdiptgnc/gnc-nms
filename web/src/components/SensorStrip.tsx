// The row of current values under a device's title (spec 9.2), each with its
// last 24 hours. A tile opens the graph of its metric.
import { api, qs, type Series } from "../api";
import { useAsync } from "../hooks";
import { useI18n, type Key } from "../i18n";
import { sparkPoints, type Tile, type TileId } from "./sensorStrip";
import { Sparkline } from "./ui/Sparkline";

export function SensorStrip({ deviceId, tiles, onPick }: { deviceId: number; tiles: Tile[]; onPick: (id: TileId) => void }) {
  const { t } = useI18n();
  if (!tiles.length) return null;
  return (
    <ul className="strip sstrip" aria-label={t("det.tiles")}>
      {tiles.map((tile) => (
        <li key={tile.id}>
          <button type="button" className="strip-item stile" onClick={() => onPick(tile.id)}>
            <span className="strip-label">{t(`tile.${tile.id}` as Key)}</span>
            <span className="stile-row">
              <span className="strip-value num">{tile.value}</span>
              {tile.id === "ports" ? tile.note && <span className="strip-note">{tile.note}</span> : <TileSpark deviceId={deviceId} kind={tile.id} />}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

function TileSpark({ deviceId, kind }: { deviceId: number; kind: TileId }) {
  const data = useAsync(() => api.get<Series[]>(`/devices/${deviceId}/graph${qs({ kind, range: "24h" })}`), [deviceId, kind]);
  return <Sparkline points={sparkPoints(kind, data.data ?? [])} w={88} h={24} />;
}
