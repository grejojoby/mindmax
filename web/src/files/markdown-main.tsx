import { createRoot } from 'react-dom/client';
import { MarkdownWindow } from './MarkdownWindow';
import '../styles.css';
import '../editor/editor-ui.css';
import './markdown-window.css';
import { applyAppearance, readAppearance } from '../appearance/appearance';

try { applyAppearance(readAppearance()); } catch { /* isolated WebKit storage may be unavailable */ }
createRoot(document.getElementById('root')!).render(<MarkdownWindow />);
