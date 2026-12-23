// /admin opened on a phone, PC or the TV browser itself.
import { openPanel } from './panel';

openPanel({ overlay: false, mount: document.getElementById('app')! });
