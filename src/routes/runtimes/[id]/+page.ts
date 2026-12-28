import { error } from '@sveltejs/kit';
import { allAdapters, getAdapter } from '$lib/data/adapters';
import type { EntryGenerator, PageLoad } from './$types';

export const prerender = true;

export const entries: EntryGenerator = () => allAdapters().map((a) => ({ id: a.id }));

export const load: PageLoad = ({ params }) => {
	const adapter = getAdapter(params.id);
	if (!adapter) error(404, `Unknown runtime: ${params.id}`);
	return { id: adapter.id };
};
