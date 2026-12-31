// The sessions page's own module: it holds the first frame until the page
// is drawn from what the tab keeps. @decision(DL-302)
import { flushSync, mount } from 'svelte';
import Identity from '../components/Identity.svelte';
import Sessions from '../components/Sessions.svelte';
import { forgetAfterSignOut } from '../lib/kept';

forgetAfterSignOut();
mount(Identity, { target: document.getElementById('identity')! });
mount(Sessions, { target: document.getElementById('page')! });
flushSync();
