// Internal filter for the offline Compose renders from compose-modules.sh.
// Never print the private models, environment, image references, or their contents.
'use strict';
const { readFileSync } = require('node:fs');
const { isDeepStrictEqual } = require('node:util');
const { isIP } = require('node:net');
const fail = message => { throw new Error(message); };

// Docker distribution references: a repository followed by a non-floating tag
// or a supported content digest. A registry's port is not a tag. No lookups.
const domainPart = '[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?';
const host = '(?:' + domainPart + '(?:\\.' + domainPart + ')*|\\[[0-9A-Fa-f:]+\\])(?::[0-9]+)?';
const part = '[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*';
const name = new RegExp('^(?:' + host + '/)?' + part + '(?:/' + part + ')*$');
const tagOrDigest = /^([^@]+?)(?::([A-Za-z0-9_][A-Za-z0-9_.-]{0,127}))?(?:@(sha256:[a-f0-9]{64}|sha384:[a-f0-9]{96}|sha512:[a-f0-9]{128}))?$/;
function isReleaseImage(value) {
    if (typeof value !== 'string' || /\s/.test(value)) return false;
    if (value.startsWith('sha256:')) return /^sha256:[a-f0-9]{64}$/.test(value);
    const m = tagOrDigest.exec(value);
    if (!m || (!m[3] && (!m[2] || m[2] === 'latest')) || m[1].length > 255 || !name.test(m[1])) return false;
    if (m[1].startsWith('[') && isIP(m[1].slice(1, m[1].indexOf(']'))) !== 6) return false;
    return true;
}

function validate(base, release, actual) {
    const entries = Object.entries(base.services || {});
    const pins = release.services || {};
    if (!entries.length || !Object.keys(pins).length) fail('Empty release image selection.');
    for (const [role, pin] of Object.entries(pins)) {
        if (!Object.hasOwn(base.services, role)) fail('Image selection contains an unselected service: ' + role);
        if (!isReleaseImage(pin.image)) fail('Expected a versioned image tag or digest for ' + role);
        if (pin.pull_policy === 'build') fail('Release images must not request a build: ' + role);
    }
    for (const [role, service] of entries) {
        if (service.build && !Object.hasOwn(pins, role)) fail('Missing release image for selected build service: ' + role);
        if (!Object.hasOwn(actual.services || {}, role)) fail('Release overlay removed selected service: ' + role);
        if (Object.hasOwn(pins, role)) {
            const pin = pins[role];
            if (actual.services[role].image !== pin.image) fail('Release image did not apply to ' + role);
            service.image = pin.image;
            if (Object.hasOwn(pin, 'pull_policy')) service.pull_policy = pin.pull_policy;
        }
    }
    // Image selection cannot add services, change commands, exposures, privileges,
    // volumes, resource names or remove a dependency via Compose !reset / !override.
    if (!isDeepStrictEqual(base, actual)) fail('Private release overlay changes settings other than image selection.');
}
try {
    const text = readFileSync(0, 'utf8');
    const end = '\n@shuomi-models-complete\n';
    if (!text.endsWith(end)) fail('Unable to render the selected configuration and private image file.');
    const parts = text.slice(0, -end.length).split('\n@shuomi-next-model\n');
    if (parts.length !== 3) fail('Incomplete release image check.');
    let models;
    try { models = parts.map(s => JSON.parse(s)); } catch { fail('Invalid Compose model in release image check.'); }
    validate(...models);
} catch (err) {
    console.error('Release check failed: ' + err.message);
    process.exitCode = 1;
}
