// The query text window (spec 9.8), served at /text.
import { mount } from 'svelte';
import TextWindow from './TextWindow.svelte';
import '../theme.css';

const target = document.getElementById('app');
if (!target) throw new Error('no #app element');

export default mount(TextWindow, { target });
