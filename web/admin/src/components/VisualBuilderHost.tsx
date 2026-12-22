import { elementorBuilderPlugin } from '../../../plugins/elementor-builder/src';
import { uploadMedia, type CanonicalLayout, type ThemeView } from '../lib/api';
import { DesignTokensDrawer } from './DesignTokensDrawer';
import { MediaPickerModal } from './MediaPickerModal';

export interface VisualBuilderHostProps {
  title: string;
  theme: ThemeView;
  initialLayout: CanonicalLayout;
  saving?: boolean;
  fullScreen?: boolean;
  status?: string;
  canPublish?: boolean;
  previewing?: boolean;
  onSave: (layout: CanonicalLayout) => Promise<void> | void;
  onPublish?: (layout: CanonicalLayout) => Promise<void> | void;
  onPreview?: () => void;
  onChange?: (layout: CanonicalLayout) => void;
  onTokensUpdated?: (tokens: Record<string, string>) => void;
  onClose?: () => void;
}

export function VisualBuilderHost(props: VisualBuilderHostProps) {
  const BuilderComponent = elementorBuilderPlugin.Component;

  return (
    <BuilderComponent
      {...props}
      onSave={(layout) => props.onSave(layout as CanonicalLayout)}
      onPublish={props.onPublish ? (layout) => props.onPublish?.(layout as CanonicalLayout) : undefined}
      onChange={props.onChange ? (layout) => props.onChange?.(layout as CanonicalLayout) : undefined}
      onUploadImage={async (file) => {
        const uploaded = await uploadMedia(file);
        return { url: uploaded.url };
      }}
      renderMediaPicker={({ open, onClose, onSelect }) => (
        <MediaPickerModal
          open={open}
          onClose={onClose}
          onSelect={(media) => onSelect(media.url)}
        />
      )}
      renderTokensDrawer={({ open, tokens, onTokensChange, onSaved, onClose }) => (
        <DesignTokensDrawer
          open={open}
          theme={props.theme}
          tokens={tokens}
          onTokensChange={onTokensChange}
          onSaved={onSaved}
          onClose={onClose}
        />
      )}
    />
  );
}
