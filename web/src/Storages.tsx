// The storages sheet: the SSD and the NAS with plain capacity bars, then the merged folder's address.
import type { Drive, Settings } from "@/api";
import { size, sizeOf } from "@/lib/utils";
import { Art, Bar, CopyButton, Icon, Sheet } from "@/ui";

function Storage({ kind, drive, lights }: { kind: "fast" | "slow"; drive?: Drive; lights?: "in" | "out" }) {
  const fast = kind === "fast";
  const share = drive && drive.total > 0 ? drive.used / drive.total : 0;
  return (
    <div className="flex min-w-0 flex-1 items-center gap-5" data-testid={fast ? "storage-fast" : "storage-safe"}>
      <Art kind={fast ? "ssd" : "nas"} lights={fast ? undefined : lights} />
      <div className="min-w-0 flex-1">
        <div className="text-[17px] leading-[22px] font-semibold">{fast ? "Fast SSD" : "Safe storage"}</div>
        <div className="text-text-2">{fast ? "Working copies" : "NAS, every file checked"}</div>
        <Bar share={share} tone={fast ? "fast" : "safe"} className="mt-3" />
        <div className="mt-2 flex justify-between gap-2 whitespace-nowrap">
          <span>{drive ? sizeOf(drive.used, drive.total) : " "}</span>
          <span className="font-semibold">{drive ? `${size(drive.free)} free` : ""}</span>
        </div>
      </div>
    </div>
  );
}

export function Storages({
  drives,
  settings,
  lights,
}: {
  drives: Drive[];
  settings?: Settings;
  lights?: "in" | "out";
}) {
  const mf = settings?.merged_folder;
  const address = mf?.smb_address || mf?.server_path || "";
  return (
    <Sheet>
      <div className="flex items-center gap-8 px-4 py-4">
        <Storage kind="fast" drive={drives.find((d) => d.name === "fast")} />
        <div className="w-px self-stretch bg-hair" />
        <Storage kind="slow" drive={drives.find((d) => d.name === "slow")} lights={lights} />
      </div>
      <div className="flex h-10 items-center gap-3 border-t px-4">
        <Icon name="folder" className="text-ink" />
        <span className="font-semibold">Merged folder</span>
        <span className="truncate text-text-2">your apps open this one</span>
        <span className="flex-1" />
        {address && (
          <>
            <span className="mono truncate" data-testid="merged-address">
              {address}
            </span>
            <CopyButton text={address} label="Copy the merged folder address" />
          </>
        )}
      </div>
    </Sheet>
  );
}
