import { get } from "svelte/store";
import { getCapabilities } from "../stores/osCapabilities";
import * as Shortcuts from "wails-shortcuts-service";
import type { MenuItemDef } from "../stores/contextMenu";
import { t } from "../stores/i18n";
import { pushToast } from "../stores/toast";
import { selectedAccount, platformActionBusy } from "../stores/platformPage";
import { LaunchPlatformAs } from "../../bindings/TcNo-Acc-Switcher/internal/platform/platformservice.js";
import { reportLaunchFailure } from "./adminFlow";
import { formatToastWithError } from "./formatWailsError";
import { pushShortcutCreatedToast } from "./shortcutToast";
import { openShortcutPropertiesModal } from "../stores/modal";

function shortcutProgramLabel(fileName: string, displayName?: string): string {
  const label = String(displayName ?? "").trim();
  if (label) return label;
  return fileName.replace(/\.(lnk|url)$/i, "").trim() || fileName;
}

export async function runShortcut(
  platformName: string,
  fileName: string,
  admin: boolean,
  isUrl: boolean,
  onAccountsRefresh: () => void,
  displayName?: string,
): Promise<void> {
  const busy = get(platformActionBusy);
  if (busy.busy) return;

  let a = admin;
  const tr = get(t);
  if (a && isUrl) {
    pushToast({
      type: "warning",
      message: tr("Toast_UrlAdminErr"),
      duration: 8000,
    });
    a = false;
  }
  try {
    const sel = get(selectedAccount);
    const uid =
      sel.platformKey === platformName ? String(sel.uniqueId ?? "").trim() : "";
    await Shortcuts.RunShortcut(platformName, fileName, a, uid);
    onAccountsRefresh();
    pushToast({
      type: "success",
      message: tr("Toast_StartedGame", {
        program: shortcutProgramLabel(fileName, displayName),
      }),
      duration: 4000,
    });
  } catch (e) {
    await reportLaunchFailure(e, platformName);
  }
}

export async function hideShortcut(
  platformName: string,
  fileName: string,
  onRefresh: () => Promise<void>,
): Promise<void> {
  const tr = get(t);
  try {
    await Shortcuts.HideShortcut(platformName, fileName);
    await onRefresh();
  } catch (e) {
    pushToast({
      type: "error",
      message: formatToastWithError(tr("Toast_SwitchFailed"), e),
      duration: 8000,
    });
  }
}

export async function openShortcutFolder(platformName: string): Promise<void> {
  const tr = get(t);
  try {
    await Shortcuts.OpenShortcutFolder(platformName);
    pushToast({
      type: "info",
      message: tr("Toast_PlaceShortcutFiles"),
      duration: 8000,
    });
  } catch (e) {
    pushToast({
      type: "error",
      message: formatToastWithError(tr("Toast_LaunchFailed"), e),
      duration: 8000,
    });
  }
}

export async function closeShortcut(
  platformName: string,
  fileName: string,
  displayName?: string,
): Promise<void> {
  const tr = get(t);
  try {
    await Shortcuts.CloseShortcut(platformName, fileName);
    pushToast({
      type: "success",
      message: tr("Toast_ClosedProgram", {
        program: shortcutProgramLabel(fileName, displayName),
      }),
      duration: 4000,
    });
  } catch (e) {
    pushToast({
      type: "error",
      message: formatToastWithError(tr("Toast_CloseFailed"), e),
      duration: 8000,
    });
  }
}

/** Opens the Shortcut tab editor; the body saves, so this only reports the outcome. */
export async function editShortcutProperties(
  platformName: string,
  fileName: string,
  onRefresh: () => Promise<void>,
  displayName?: string,
): Promise<void> {
  const tr = get(t);
  const name = shortcutProgramLabel(fileName, displayName);
  let properties;
  try {
    properties = await Shortcuts.GetShortcutProperties(platformName, fileName);
  } catch (e) {
    pushToast({
      type: "error",
      message: formatToastWithError(tr("Shortcut_Properties_LoadFailed"), e),
      duration: 8000,
    });
    return;
  }
  const saved = await openShortcutPropertiesModal({
    title: tr("Shortcut_Properties_Title", { name }),
    platformName,
    properties,
  });
  if (!saved) return;
  await onRefresh();
  pushToast({
    type: "success",
    message: tr("Shortcut_Properties_Saved", { name }),
    duration: 4000,
  });
}

export function buildShortcutContextMenu(opts: {
  platformName: string;
  fileName: string;
  swapLabel: string;
  onRunAsAdmin: () => void;
  /** Absent when the shortcut starts no program, which leaves nothing to close. */
  onClose?: () => void;
  onHide: () => void;
  /** Absent for shortcuts with no target to edit, such as .url links. */
  onProperties?: () => void;
  reorder?: () => {
    canMoveLeft: boolean;
    canMoveRight: boolean;
    canPin: boolean;
    canUnpin: boolean;
    canMoveToPinned: boolean;
    canMoveToDropdown: boolean;
    onMoveLeft: () => void;
    onMoveRight: () => void;
    onPin: () => void;
    onUnpin: () => void;
    onMoveToPinned: () => void;
    onMoveToDropdown: () => void;
  };
}): () => MenuItemDef[] {
  return () => {
    const tr = get(t);
    const sel = get(selectedAccount);
    const busy = get(platformActionBusy).busy;
    const hasSel =
      sel.platformKey === opts.platformName &&
      String(sel.uniqueId ?? "").trim() !== "";
    const swapName =
      opts.swapLabel || String(sel.displayName ?? "").trim() || sel.uniqueId;
    const swapLabel = hasSel
      ? tr("Context_CreateShortcut_SwapTo").replace("{name}", swapName)
      : tr("Context_CreateShortcut_SelectAccount");
    const reorder = opts.reorder?.();
    const reorderItems: MenuItemDef[] = reorder
      ? [
          {
            label: tr("Context_Reorder"),
            children: [
              {
                label: tr("Context_MoveLeft"),
                disabled: !reorder.canMoveLeft || busy,
                action: reorder.onMoveLeft,
              },
              {
                label: tr("Context_MoveRight"),
                disabled: !reorder.canMoveRight || busy,
                action: reorder.onMoveRight,
              },
              {
                label: tr("Context_Pin"),
                disabled: !reorder.canPin || busy,
                action: reorder.onPin,
              },
              {
                label: tr("Context_Unpin"),
                disabled: !reorder.canUnpin || busy,
                action: reorder.onUnpin,
              },
              {
                label: tr("Context_MoveToPinned"),
                disabled: !reorder.canMoveToPinned || busy,
                action: reorder.onMoveToPinned,
              },
              {
                label: tr("Context_MoveToDropdown"),
                disabled: !reorder.canMoveToDropdown || busy,
                action: reorder.onMoveToDropdown,
              },
            ],
          },
        ]
      : [];

    const caps = getCapabilities();
    return [
      ...(!caps.shortcuts
        ? []
        : [
            {
              label: swapLabel,
              disabled: !hasSel || busy,
              action: async () => {
                if (!hasSel) return;
                try {
                  const res = await Shortcuts.CreateGameAccountShortcut(
                    opts.platformName,
                    sel.uniqueId,
                    sel.displayName,
                    sel.accountLogin,
                    opts.fileName,
                  );
                  pushShortcutCreatedToast(res, tr, 8000);
                } catch (e: unknown) {
                  pushToast({
                    type: "error",
                    message: formatToastWithError(
                      tr("Toast_CreateShortcutFailed"),
                      e,
                    ),
                    duration: 8000,
                  });
                }
              },
            },
          ]),
      ...(!caps.elevation
        ? []
        : [
            {
              label: tr("Context_RunAdmin"),
              disabled: busy,
              action: opts.onRunAsAdmin,
            },
          ]),
      ...(opts.onClose
        ? [{ label: tr("Context_Exit"), disabled: busy, action: opts.onClose }]
        : []),
      ...reorderItems,
      {
        label: tr("Context_Hide"),
        disabled: busy,
        action: opts.onHide,
      },
      ...(opts.onProperties && caps.shortcuts
        ? [
            {
              label: tr("Context_ShortcutProperties"),
              disabled: busy,
              action: opts.onProperties,
            },
          ]
        : []),
    ];
  };
}

export function buildPlatformContextMenu(
  platformName: string,
  onClose?: () => void,
): () => MenuItemDef[] {
  return () => {
    const tr = get(t);
    const busy = get(platformActionBusy).busy;
    return [
      // Off Windows RunSelfElevatedAndWait is unimplemented, so the entry would
      // launch un-elevated while claiming otherwise.
      ...(!getCapabilities().elevation
        ? []
        : [
            {
              label: tr("Context_RunAdmin"),
              disabled: busy,
              action: () => {
                void LaunchPlatformAs(platformName, true).catch(
                  (e: unknown) => {
                    void reportLaunchFailure(e, platformName);
                  },
                );
              },
            },
          ]),
      ...(onClose
        ? [{ label: tr("Context_Exit"), disabled: busy, action: onClose }]
        : []),
    ];
  };
}
