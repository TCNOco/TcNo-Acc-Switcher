<script lang="ts">
  import { createEventDispatcher, onMount, tick } from "svelte";
  import ModalBodyShell from "./ModalBodyShell.svelte";
  import { t } from "../../stores/i18n";
  import * as Shortcuts from "wails-shortcuts-service";
  import type { ShortcutProperties } from "../../../bindings/TcNo-Acc-Switcher/internal/shortcuts/models.js";
  import { formatWailsError } from "../../lib/formatWailsError";
  import { appendLaunchArg, hasLaunchArg } from "../../lib/launchArgs";

  export let platformName = "";
  export let properties: ShortcutProperties;
  export let positiveLabel = "";
  export let negativeLabel = "";

  const dispatch = createEventDispatcher<{ resolve: boolean | null }>();

  // Backend errors are i18n keys, so they read as sentences here.
  const errorKeys = new Set([
    "Shortcut_Properties_ErrUnsupported",
    "Shortcut_Properties_ErrTargetMissing",
    "Shortcut_Properties_ErrTargetNotExe",
    "Shortcut_Properties_ErrStartInMissing",
    "Shortcut_Properties_ErrArgsInvalid",
  ]);

  let target = properties.target ?? "";
  let args = properties.arguments ?? "";
  let startIn = properties.workingDir ?? "";
  let saving = false;
  let error = "";
  let argsInput: HTMLInputElement | undefined;

  $: suggestions = properties.suggestions ?? [];
  $: isOriginal =
    target.trim() === (properties.originalTarget ?? "") &&
    args.trim() === (properties.originalArguments ?? "") &&
    startIn.trim() === (properties.originalWorkingDir ?? "");
  $: canSave = !saving && target.trim() !== "";

  function addSuggestion(arg: string): void {
    args = appendLaunchArg(args, arg);
    error = "";
    void tick().then(() => argsInput?.focus());
  }

  function restoreOriginal(): void {
    target = properties.originalTarget ?? "";
    args = properties.originalArguments ?? "";
    startIn = properties.originalWorkingDir ?? "";
    error = "";
  }

  async function save(): Promise<void> {
    if (!canSave) return;
    saving = true;
    error = "";
    try {
      await Shortcuts.SaveShortcutProperties(platformName, properties.fileName, target, args, startIn);
      dispatch("resolve", true);
    } catch (e) {
      const msg = formatWailsError(e, { i18nFirstLineKeys: errorKeys, translateMessage: (k) => $t(k) });
      error = msg.split("\n")[0] || msg;
    } finally {
      saving = false;
    }
  }

  function cancel(): void {
    dispatch("resolve", null);
  }

  function onKeydown(e: KeyboardEvent): void {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      void save();
    }
  }

  onMount(() => {
    void tick().then(() => requestAnimationFrame(() => argsInput?.focus()));
  });
</script>

<div class="modal-block shortcut-props">
  <ModalBodyShell html={$t("Shortcut_Properties_Body")} />

  <label class="shortcut-props__field">
    <span class="shortcut-props__label">{$t("Shortcut_Properties_Target")}</span>
    <input class="modal-input" type="text" spellcheck="false" bind:value={target} on:keydown={onKeydown} />
  </label>

  <label class="shortcut-props__field">
    <span class="shortcut-props__label">{$t("Shortcut_Properties_Arguments")}</span>
    <input
      bind:this={argsInput}
      class="modal-input"
      type="text"
      spellcheck="false"
      bind:value={args}
      on:keydown={onKeydown}
    />
  </label>

  {#if suggestions.length > 0}
    <div class="shortcut-props__field">
      <span class="shortcut-props__label">{$t("Shortcut_Properties_Suggestions")}</span>
      <div class="shortcut-props__chips">
        {#each suggestions as s (s.Arg)}
          <button
            type="button"
            class="btnicontext shortcut-props__chip"
            title={s.Description || s.Arg}
            disabled={hasLaunchArg(args, s.Arg)}
            on:click={() => addSuggestion(s.Arg)}
          >
            <code>{s.Arg}</code>
            {#if s.Description}<span class="shortcut-props__chip-desc">{s.Description}</span>{/if}
          </button>
        {/each}
      </div>
    </div>
  {/if}

  <label class="shortcut-props__field">
    <span class="shortcut-props__label">{$t("Shortcut_Properties_StartIn")}</span>
    <input
      class="modal-input"
      type="text"
      spellcheck="false"
      placeholder={$t("Shortcut_Properties_StartInPlaceholder")}
      bind:value={startIn}
      on:keydown={onKeydown}
    />
  </label>

  {#if properties.customized}
    <p class="shortcut-props__note">{$t("Shortcut_Properties_Edited")}</p>
  {/if}
  {#if error}
    <p class="shortcut-props__error" role="alert">{error}</p>
  {/if}

  <div class="modal-inline-actions settingsCol inputAndButton">
    <button type="button" class="btnicontext" disabled={isOriginal || saving} on:click={restoreOriginal}>
      <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4a8 8 0 1 1-7.4 5h2.2A6 6 0 1 0 12 6v3L7.5 5 12 1z"/></svg>
      {$t("Shortcut_Properties_Restore")}
    </button>
    <span class="modal-actions-spacer"></span>
    <button type="button" class="btnicontext modal-primary" disabled={!canSave} on:click={() => void save()}>
      <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M3.2 12.0 5.6 9.6l3.8 3.8L18.4 4.4l2.4 2.4L9.4 18.2z"/></svg>
      {positiveLabel}
    </button>
    <button type="button" class="btnicontext" disabled={saving} on:click={cancel}>
      <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M4.6 2.9 12 10.3l7.4-7.4 1.7 1.7L13.7 12l7.4 7.4-1.7 1.7L12 13.7l-7.4 7.4-1.7-1.7L10.3 12 2.9 4.6z"/></svg>
      {negativeLabel}
    </button>
  </div>
</div>

<style lang="scss">
  /* A set width, not one taken from the text: the shell sizes the frame from its content
     before and after it settles, so content-led width visibly jumps as the frame opens.
     Paths need room, so this is roomy; max-width keeps it inside small windows. */
  .shortcut-props {
    width: 48rem;
    max-width: 100%;
  }

  .shortcut-props__field {
    display: grid;
    gap: 0.3rem;
    min-width: 0;
  }

  .shortcut-props__label {
    font-size: 0.85rem;
    font-weight: 600;
  }

  .shortcut-props__chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }

  .shortcut-props__chip {
    display: inline-flex;
    align-items: baseline;
    gap: 0.4rem;
  }

  .shortcut-props__chip-desc {
    font-size: 0.8rem;
    opacity: 0.75;
  }

  .shortcut-props__note,
  .shortcut-props__error {
    margin: 0;
    font-size: 0.85rem;
  }

  .shortcut-props__note {
    opacity: 0.75;
  }

  .shortcut-props__error {
    color: var(--role-error, #ff6b6b);
  }
</style>
