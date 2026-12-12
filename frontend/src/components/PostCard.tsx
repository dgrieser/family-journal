import { useState, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import api from '../api';
import { MessageSquare, Trash2, Edit2, Download, User as UserIcon, Tag, Send, Paperclip, FolderInput } from 'lucide-react';
import { useAuthStore } from '../store';
import type { Post, Hashtag, Person, Attachment, Comment } from '../types';
import { userName } from '../types';
import { getTagColors, TAG_PATTERN } from '../utils/tagColors';
import { extractError } from '../utils/apiError';
import { ErrorAlert } from './ErrorAlert';
import { PostForm } from './PostForm';
import { ConfirmDialog } from './ConfirmDialog';
import { SaveToVaultDialog } from './SaveToVaultDialog';
import { useToneGate } from '../features/discussions/tone';

function renderTextWithTags(text: string) {
  const parts = text.split(TAG_PATTERN);
  return parts.map((part, i) => {
    if (/^[@#][\p{L}\d_]+$/u.test(part)) {
      const name = part.slice(1);
      const { color, background, border } = getTagColors(name);
      return (
        <span
          key={i}
          style={{ color, background, border: `1px solid ${border}` }}
          className="inline rounded px-1 py-0.5 text-xs font-medium mx-0.5 whitespace-nowrap"
        >
          {part}
        </span>
      );
    }
    return part;
  });
}

interface PostCardProps {
  post: Post;
  onUpdate: () => void;
}

export const PostCard = ({ post, onUpdate }: PostCardProps) => {
  const { t, i18n } = useTranslation();
  const { user } = useAuthStore();
  const canWrite = !!user?.capabilities.includes('journal.write');
  const canEditOthers = user?.member_role === 'owner' || user?.member_role === 'parent';
  const canModifyPost = canWrite && (canEditOthers || user?.id === post.user_id);
  const [isEditing, setIsEditing] = useState(false);
  const [commentText, setCommentText] = useState('');
  const [showComments, setShowComments] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [editingCommentId, setEditingCommentId] = useState<number | null>(null);
  const [editCommentText, setEditCommentText] = useState('');
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [vaultAttachment, setVaultAttachment] = useState<Attachment | null>(null);
  const canSaveToVault = !!user?.capabilities.includes('documents.write');
  const pendingDelete = useRef<(() => Promise<void>) | null>(null);
  const tone = useToneGate();
  const [commentSending, setCommentSending] = useState(false);

  const handleDelete = () => {
    pendingDelete.current = async () => {
      await api.delete(`/posts/${post.id}`);
      setError(null);
      onUpdate();
    };
    setConfirmOpen(true);
  };

  const handleAddComment = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!commentText.trim() || commentSending) return;
    setCommentSending(true);
    try {
      // Tone check before sending; "edit" or "use suggestion" keeps the text in the input.
      if (!(await tone.approve(commentText, setCommentText))) return;
      await api.post(`/posts/${post.id}/comments`, { text: commentText });
      setCommentText('');
      setError(null);
      onUpdate();
    } catch (err) {
      setError(extractError(err, t('comment_error')));
    } finally {
      setCommentSending(false);
    }
  };

  const handleDeleteComment = (commentId: number) => {
    pendingDelete.current = async () => {
      await api.delete(`/comments/${commentId}`);
      setError(null);
      onUpdate();
    };
    setConfirmOpen(true);
  };

  const handleConfirmDelete = async () => {
    if (!pendingDelete.current) return;
    try {
      await pendingDelete.current();
      setConfirmOpen(false);
    } catch (err) {
      setError(extractError(err, t('delete_error')));
    } finally {
      pendingDelete.current = null;
    }
  };

  const handleEditComment = (comment: Comment) => {
    setEditingCommentId(comment.id);
    setEditCommentText(comment.text);
  };

  const handleSaveComment = async (commentId: number) => {
    const trimmed = editCommentText.trim();
    if (!trimmed) return;
    try {
      await api.put(`/comments/${commentId}`, { text: trimmed });
      setEditingCommentId(null);
      setEditCommentText('');
      setError(null);
      onUpdate();
    } catch (err) {
      setError(extractError(err, t('comment_edit_error')));
    }
  };

  const handleCancelEditComment = () => {
    setEditingCommentId(null);
    setEditCommentText('');
  };

  if (isEditing) {
    return (
      <div className="bg-white rounded-lg border border-violet-300 ring-1 ring-violet-100 p-5 mb-3">
        <PostForm
          initialData={post}
          onSuccess={() => { setIsEditing(false); onUpdate(); }}
          onCancel={() => setIsEditing(false)}
          embedded
        />
      </div>
    );
  }

  return (
    <div className="bg-white rounded-lg border border-slate-200 p-5 mb-3">
      {/* Header */}
      <div className="flex justify-between items-start mb-3">
        <div>
          <span className="text-xs text-stone-900 block">
            {(() => {
              const local = post.date.slice(0, 16); // "YYYY-MM-DDTHH:MM" — no Z, parsed as local time
              const hasTime = local.slice(11) !== '00:00';
              return hasTime
                ? new Date(local).toLocaleString(i18n.language, { weekday: 'long', year: 'numeric', month: 'long', day: 'numeric', hour: '2-digit', minute: '2-digit' })
                : new Date(local).toLocaleDateString(i18n.language, { weekday: 'long', year: 'numeric', month: 'long', day: 'numeric' });
            })()}
          </span>
          <span className="text-xs text-stone-400 block mt-0.5">{userName(post.user)}</span>
        </div>
        {canModifyPost && (
          <div className="flex gap-1">
            <button
              onClick={() => setIsEditing(true)}
              className="p-1.5 text-stone-400 hover:text-stone-600 hover:bg-stone-100 rounded transition-colors"
            >
              <Edit2 size={15} />
            </button>
            <button
              onClick={handleDelete}
              className="p-1.5 text-stone-400 hover:text-red-600 hover:bg-red-50 rounded transition-colors"
            >
              <Trash2 size={15} />
            </button>
          </div>
        )}
      </div>

      {/* Error */}
      {error && <ErrorAlert message={error} onDismiss={() => setError(null)} className="mb-3" />}

      {/* Content */}
      <p className="text-stone-700 whitespace-pre-wrap mb-4 leading-relaxed text-sm">{renderTextWithTags(post.text)}</p>

      {/* Tags */}
      {(post.hashtags?.length > 0 || post.persons?.length > 0) && (
        <div className="flex flex-wrap gap-1.5 mb-4">
          {post.hashtags?.map((h: Hashtag) => {
            const { color, background, border } = getTagColors(h.name);
            return (
              <span key={h.id} style={{ color, background, border: `1px solid ${border}` }} className="inline-flex items-center gap-1 px-2 py-0.5 rounded text-xs font-medium">
                <Tag size={11} /> {h.name}
              </span>
            );
          })}
          {post.persons?.map((p: Person) => {
            const { color, background, border } = getTagColors(p.name);
            return (
              <span key={p.id} style={{ color, background, border: `1px solid ${border}` }} className="inline-flex items-center gap-1 px-2 py-0.5 rounded text-xs font-medium">
                <UserIcon size={11} /> {p.name}
              </span>
            );
          })}
        </div>
      )}

      {/* Attachments */}
      {post.attachments?.length > 0 && (
        <div className="border-t border-slate-100 pt-4 mb-4">
          <h4 className="text-xs font-medium text-stone-400 uppercase tracking-wider mb-2.5">{t('attachments')}</h4>
          <div className="grid grid-cols-2 md:grid-cols-3 gap-2">
            {post.attachments.map((a: Attachment) => (
              <div key={a.id} className="space-y-1">
                {a.file_type.startsWith('image/') ? (
                  <img
                    src={`${api.defaults.baseURL}/attachments/${a.id}/download`}
                    alt={a.file_name}
                    className="w-full h-28 object-cover rounded border border-slate-200"
                  />
                ) : (
                  <div className="w-full h-28 bg-slate-50 rounded border border-slate-200 flex items-center justify-center text-slate-300">
                    <Paperclip size={22} />
                  </div>
                )}
                <a
                  href={`${api.defaults.baseURL}/attachments/${a.id}/download`}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="flex items-center justify-between p-2 border border-slate-200 rounded hover:bg-slate-50 text-xs text-slate-600 transition-colors"
                >
                  <span className="truncate">{a.file_name}</span>
                  <Download size={12} className="flex-shrink-0 ml-1 text-stone-400" />
                </a>
                {canSaveToVault && (
                  <button
                    type="button"
                    onClick={() => setVaultAttachment(a)}
                    className="w-full flex items-center justify-center gap-1.5 p-1.5 text-xs text-stone-500 hover:text-violet-700 hover:bg-violet-50 rounded transition-colors"
                  >
                    <FolderInput size={12} />
                    {t('save_to_vault')}
                  </button>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Comments toggle */}
      <div className="border-t border-slate-100 pt-3">
        <button
          onClick={() => setShowComments(!showComments)}
          className="inline-flex items-center gap-1.5 text-stone-400 hover:text-stone-600 text-xs font-medium transition-colors"
        >
          <MessageSquare size={15} />
          <span>{post.comments?.length || 0}</span>
        </button>
      </div>

      <SaveToVaultDialog attachment={vaultAttachment} onClose={() => setVaultAttachment(null)} />
      <ConfirmDialog
        open={confirmOpen}
        onConfirm={handleConfirmDelete}
        onCancel={() => { setConfirmOpen(false); pendingDelete.current = null; }}
      />

      {/* Comments */}
      {showComments && (
        <div className="mt-3 space-y-2">
          {post.comments?.map((c: Comment) => (
            <div key={c.id} className="bg-slate-50 border border-slate-100 px-3 py-2 rounded group relative">
              <div className="text-xs text-stone-500 mb-0.5">
                <span>{userName(c.user)}</span>
                <span className="mx-1 text-stone-300">·</span>
                <span className="text-stone-400">{new Date(c.created_at).toLocaleString(i18n.language, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })}</span>
              </div>
              {editingCommentId === c.id ? (
                <div className="mt-1">
                  <textarea
                    value={editCommentText}
                    onChange={(e) => setEditCommentText(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); handleSaveComment(c.id); }
                      else if (e.key === 'Escape') { handleCancelEditComment(); }
                    }}
                    className="w-full text-sm text-stone-700 border border-violet-300 rounded px-2 py-1.5 resize-none focus:outline-none focus:border-violet-500 focus:ring-inset focus:ring-1 focus:ring-violet-500 transition"
                    rows={2}
                    autoFocus
                  />
                  <div className="flex gap-2 mt-1.5">
                    <button
                      onClick={() => handleSaveComment(c.id)}
                      disabled={!editCommentText.trim()}
                      className="text-xs font-medium text-white bg-violet-600 hover:bg-violet-500 px-2.5 py-1 rounded transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
                    >
                      {t('save')}
                    </button>
                    <button
                      onClick={handleCancelEditComment}
                      className="text-xs font-medium text-stone-500 hover:text-stone-700 px-2.5 py-1 rounded transition-colors"
                    >
                      {t('cancel')}
                    </button>
                  </div>
                </div>
              ) : (
                <>
                  <div className="text-sm text-stone-700 pr-12">{c.text}</div>
                  {canWrite && (user?.id === c.user?.id || canEditOthers) && (
                    <div className="absolute top-2 right-2 flex gap-0.5 sm:opacity-0 sm:group-hover:opacity-100 transition">
                      {user?.id === c.user?.id && (
                        <button
                          onClick={() => handleEditComment(c)}
                          className="p-0.5 text-stone-300 hover:text-violet-500"
                          aria-label={t('edit')}
                        >
                          <Edit2 size={13} />
                        </button>
                      )}
                      <button
                        onClick={() => handleDeleteComment(c.id)}
                        className="p-0.5 text-stone-300 hover:text-red-500"
                      >
                        <Trash2 size={13} />
                      </button>
                    </div>
                  )}
                </>
              )}
            </div>
          ))}
          <form onSubmit={handleAddComment} className="flex mt-2 rounded-md overflow-hidden border border-slate-200 focus-within:border-violet-500 focus-within:ring-1 focus-within:ring-violet-500 transition">
            <input
              type="text"
              value={commentText}
              onChange={(e) => setCommentText(e.target.value)}
              placeholder={t('add_comment')}
              className="flex-1 px-3 py-2 text-sm bg-white outline-none text-stone-800 placeholder:text-stone-400"
            />
            <button
              type="submit"
              disabled={commentSending}
              className="bg-violet-600 text-white px-3 py-2 text-sm hover:bg-violet-500 disabled:opacity-60 transition-colors flex items-center"
            >
              <Send size={14} />
            </button>
          </form>
          {tone.dialog}
        </div>
      )}
    </div>
  );
};
