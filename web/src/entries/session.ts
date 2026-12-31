// A session's page's own module, as the list's is. The page stands at its
// end in its first frame. @decision(DL-302)
import { flushSync, mount } from 'svelte';
import Identity from '../components/Identity.svelte';
import SessionDetail from '../components/SessionDetail.svelte';

mount(Identity, { target: document.getElementById('identity')! });
mount(SessionDetail, { target: document.getElementById('page')! });
flushSync();
scrollTo({ top: document.documentElement.scrollHeight, behavior: 'instant' });
