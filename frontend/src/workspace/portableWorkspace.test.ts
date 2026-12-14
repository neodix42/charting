import {describe,expect,it} from 'vitest';
import {portableBytes,portableError} from './portableWorkspace';

describe('portable workspace presentation',()=>{
 it('shows actionable known errors and never reflects unknown credential-bearing failures',()=>{
  const fallback='Could not complete the workspace transfer.';
  expect(portableError(new Error('Incorrect password or damaged archive.'),fallback)).toBe('Incorrect password or damaged archive.');
  expect(portableError('Choose the workspace file again.',fallback)).toBe('Choose the workspace file again.');
  expect(portableError(new Error('storage error: apiKey=private-credential; password=secret-passphrase'),fallback)).toBe(fallback);
  expect(portableError('Incorrect password or damaged archive. secret-passphrase',fallback)).toBe(fallback);
  expect(portableError({message:'private-credential',toString(){throw Error('must not serialize a credential-bearing payload');}},fallback)).toBe(fallback);
  expect(portableError(null,fallback)).toBe(fallback);
 });
 it('uses explicit unavailable values for invalid estimates and supports large downloaded archives',()=>{
  expect(portableBytes(Number.NaN)).toBe('Unavailable');
  expect(portableBytes(Number.POSITIVE_INFINITY)).toBe('Unavailable');
  expect(portableBytes(-1)).toBe('Unavailable');
  expect(portableBytes(0)).toBe('0 B');
  expect(portableBytes(1536)).toBe('1.5 KiB');
  expect(portableBytes(2.5*1024**3)).toBe('2.5 GiB');
  expect(portableBytes(1.25*1024**4)).toBe('1.3 TiB');
 });
});
