import manifest from '../plugin.json';
import { ElementorBuilder } from './ElementorBuilder';
import type { VisualBuilderHostProps } from './types';

export { ElementorBuilder };
export type { VisualBuilderHostProps };
export const pluginManifest = manifest;

export const elementorBuilderPlugin = {
  id: manifest.id,
  name: manifest.name,
  version: manifest.version,
  Component: ElementorBuilder,
};
