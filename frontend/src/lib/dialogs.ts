/** True when the dialog with this id is the topmost open one (last in document order). */
export const isTopDialog = (id: string) => {
  const dialogs = document.querySelectorAll<HTMLElement>('[data-modal-id]');
  return dialogs.item(dialogs.length - 1)?.dataset.modalId === id;
};
