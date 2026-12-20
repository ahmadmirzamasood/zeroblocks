import Image from '@tiptap/extension-image';
import Link from '@tiptap/extension-link';
import Placeholder from '@tiptap/extension-placeholder';
import { EditorContent, useEditor } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import { useEffect, useRef, useState } from 'react';
import type { CanonicalLayout, MediaView } from '../lib/api';
import { MediaPickerModal } from './MediaPickerModal';

export interface TiptapEditorProps {
  value: CanonicalLayout;
  onChange: (next: CanonicalLayout) => void;
  revisionKey?: string;
}

const emptyDoc = {
  type: 'doc',
  content: [{ type: 'paragraph' }],
};

export function TiptapEditor({ value, onChange, revisionKey }: TiptapEditorProps) {
  const [mediaPickerOpen, setMediaPickerOpen] = useState(false);
  const lastRevisionKey = useRef(revisionKey);

  const editor = useEditor({
    extensions: [
      StarterKit,
      Link.configure({
        openOnClick: false,
        HTMLAttributes: {
          rel: 'noopener noreferrer',
          class: 'text-slate-900 underline',
        },
      }),
      Image.configure({
        HTMLAttributes: {
          class: 'my-4 max-w-full rounded-xl border border-slate-200',
        },
      }),
      Placeholder.configure({
        placeholder: 'Write your story, add headings, lists, quotes, or insert images...',
      }),
    ],
    content: value.doc ?? emptyDoc,
    editorProps: {
      attributes: {
        class:
          'min-h-[340px] px-5 py-4 text-sm leading-7 text-slate-800 outline-none [&_h2]:mt-6 [&_h2]:mb-2 [&_h2]:text-xl [&_h2]:font-semibold [&_h3]:mt-5 [&_h3]:mb-2 [&_h3]:text-lg [&_h3]:font-semibold [&_p]:mb-3 [&_ul]:mb-3 [&_ul]:list-disc [&_ul]:pl-6 [&_ol]:mb-3 [&_ol]:list-decimal [&_ol]:pl-6 [&_blockquote]:my-4 [&_blockquote]:border-l-4 [&_blockquote]:border-slate-300 [&_blockquote]:pl-4 [&_blockquote]:italic [&_blockquote]:text-slate-600 [&_pre]:my-4 [&_pre]:overflow-x-auto [&_pre]:rounded-xl [&_pre]:bg-slate-900 [&_pre]:p-4 [&_pre]:text-xs [&_pre]:text-slate-100 [&_code]:rounded [&_code]:bg-slate-100 [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs',
      },
    },
    onUpdate: ({ editor: ed }) => {
      onChange({
        version: 1,
        editor: 'document',
        doc: ed.getJSON() as Record<string, unknown>,
      });
    },
  });

  // Sync external document reloads (e.g., loading an item or restoring a revision).
  useEffect(() => {
    if (!editor) return;
    if (revisionKey !== lastRevisionKey.current) {
      lastRevisionKey.current = revisionKey;
      editor.commands.setContent(value.doc ?? emptyDoc, { emitUpdate: false });
    }
  }, [editor, revisionKey, value.doc]);

  function handleSetLink() {
    if (!editor) return;
    const prev = (editor.getAttributes('link').href as string | undefined) ?? '';
    const url = window.prompt('Enter URL (https://... or /path)', prev);
    if (url === null) return;
    const trimmed = url.trim();
    if (!trimmed) {
      editor.chain().focus().extendMarkRange('link').unsetLink().run();
      return;
    }
    if (
      !trimmed.startsWith('https://') &&
      !trimmed.startsWith('http://') &&
      !trimmed.startsWith('/') &&
      !trimmed.startsWith('mailto:')
    ) {
      return;
    }
    editor.chain().focus().extendMarkRange('link').setLink({ href: trimmed }).run();
  }

  function handleInsertImage(m: MediaView) {
    if (!editor) return;
    const src = m.variants?.lg_webp?.url ?? m.variants?.md_webp?.url ?? m.url;
    editor
      .chain()
      .focus()
      .setImage({ src, alt: m.alt_text || m.filename })
      .run();
  }

  if (!editor) {
    return (
      <div className="rounded-xl border border-slate-200 bg-white p-6 text-sm text-slate-500">
        Initializing editor...
      </div>
    );
  }

  return (
    <div className="overflow-hidden rounded-xl border border-slate-200 bg-white">
      <div className="flex flex-wrap items-center gap-1 border-b border-slate-200 bg-slate-50 px-2.5 py-2">
        <ToolbarBtn
          active={editor.isActive('bold')}
          onClick={() => editor.chain().focus().toggleBold().run()}
          label="B"
          title="Bold"
        />
        <ToolbarBtn
          active={editor.isActive('italic')}
          onClick={() => editor.chain().focus().toggleItalic().run()}
          label="I"
          title="Italic"
        />
        <ToolbarBtn
          active={editor.isActive('strike')}
          onClick={() => editor.chain().focus().toggleStrike().run()}
          label="S"
          title="Strikethrough"
        />
        <ToolbarBtn
          active={editor.isActive('code')}
          onClick={() => editor.chain().focus().toggleCode().run()}
          label="</>"
          title="Inline code"
        />
        <span className="mx-1 h-4 w-px bg-slate-200" />
        <ToolbarBtn
          active={editor.isActive('heading', { level: 2 })}
          onClick={() => editor.chain().focus().toggleHeading({ level: 2 }).run()}
          label="H2"
          title="Heading 2"
        />
        <ToolbarBtn
          active={editor.isActive('heading', { level: 3 })}
          onClick={() => editor.chain().focus().toggleHeading({ level: 3 }).run()}
          label="H3"
          title="Heading 3"
        />
        <ToolbarBtn
          active={editor.isActive('bulletList')}
          onClick={() => editor.chain().focus().toggleBulletList().run()}
          label="• List"
          title="Bullet list"
        />
        <ToolbarBtn
          active={editor.isActive('orderedList')}
          onClick={() => editor.chain().focus().toggleOrderedList().run()}
          label="1. List"
          title="Ordered list"
        />
        <ToolbarBtn
          active={editor.isActive('blockquote')}
          onClick={() => editor.chain().focus().toggleBlockquote().run()}
          label="Quote"
          title="Blockquote"
        />
        <ToolbarBtn
          active={editor.isActive('codeBlock')}
          onClick={() => editor.chain().focus().toggleCodeBlock().run()}
          label="Code"
          title="Code block"
        />
        <span className="mx-1 h-4 w-px bg-slate-200" />
        <ToolbarBtn
          active={editor.isActive('link')}
          onClick={handleSetLink}
          label="Link"
          title="Insert link"
        />
        <ToolbarBtn
          active={false}
          onClick={() => setMediaPickerOpen(true)}
          label="Image"
          title="Insert image from Media Library"
        />
        <span className="mx-1 h-4 w-px bg-slate-200" />
        <ToolbarBtn
          active={false}
          onClick={() => editor.chain().focus().undo().run()}
          disabled={!editor.can().undo()}
          label="Undo"
          title="Undo"
        />
        <ToolbarBtn
          active={false}
          onClick={() => editor.chain().focus().redo().run()}
          disabled={!editor.can().redo()}
          label="Redo"
          title="Redo"
        />
      </div>

      <EditorContent editor={editor} />

      <MediaPickerModal
        open={mediaPickerOpen}
        onClose={() => setMediaPickerOpen(false)}
        onSelect={handleInsertImage}
        imagesOnly
      />
    </div>
  );
}

function ToolbarBtn({
  active,
  disabled,
  onClick,
  label,
  title,
}: {
  active: boolean;
  disabled?: boolean;
  onClick: () => void;
  label: string;
  title: string;
}) {
  return (
    <button
      type="button"
      title={title}
      disabled={disabled}
      onClick={onClick}
      className={`rounded-md px-2 py-1 text-xs font-medium transition ${
        active
          ? 'bg-slate-900 text-white'
          : 'text-slate-700 hover:bg-slate-200/70'
      } disabled:opacity-40`}
    >
      {label}
    </button>
  );
}
