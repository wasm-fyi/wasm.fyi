import type {MachineId} from '../data/types';
/** The benchmark machines by name; shown before results load and after. */
export const MACHINE_NAMES:Record<MachineId,string>={m1:'AMD Ryzen 7 7800X3D',m2:'Apple M4 Max',m3:'AMD Ryzen 9 5950X'};

/** Human-readable URL slugs (`?m=`) for each machine. */
export const MACHINE_SLUGS:Record<MachineId,string>={m1:'ryzen-7-7800x3d',m2:'apple-m4-max',m3:'ryzen-9-5950x'};

const MACHINE_ALIASES:Record<string,MachineId>={
 m1:'m1','ryzen-7-7800x3d':'m1','amd-ryzen-7-7800x3d':'m1','linux-amd64':'m1',
 m2:'m2','apple-m4-max':'m2','darwin-arm64':'m2',
 m3:'m3','ryzen-9-5950x':'m3','amd-ryzen-9-5950x':'m3','linux-amd64-5950x':'m3'
};

export function parseMachineParam(raw:string|null|undefined):MachineId|undefined{
 if(!raw)return undefined;
 return MACHINE_ALIASES[raw.trim().toLowerCase()];
}

export function formatMachineParam(machine:MachineId):string{
 return MACHINE_SLUGS[machine]??machine;
}
