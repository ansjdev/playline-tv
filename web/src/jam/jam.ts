// /jam: anyone on the network pastes their Jam link from the phone and it shows on the TV as a QR.
import './jam.css';
import { post } from '../shared/api';

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const msg = $<HTMLDivElement>('msg');
const input = $<HTMLInputElement>('link');

const say = (t: string, ok = false) => {
  msg.textContent = t;
  msg.className = ok ? 'ok' : 'err';
};

async function save(link: string): Promise<void> {
  await post('/api/jam', { link });
}

$<HTMLFormElement>('f').onsubmit = async (e) => {
  e.preventDefault();
  try {
    await save(input.value);
    say('Pronto! O QR da Jam já aparece na TV.', true);
  } catch (err) {
    say((err as Error).message);
  }
};

$<HTMLButtonElement>('clear').onclick = async () => {
  try {
    await save('');
    input.value = '';
    say('A Jam saiu da TV.', true);
  } catch (err) {
    say((err as Error).message);
  }
};
