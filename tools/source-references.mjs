import assert from 'node:assert/strict'
import {createHash} from 'node:crypto'
import {readFileSync} from 'node:fs'

const read = file => JSON.parse(readFileSync(new URL(`../${file}`, import.meta.url), 'utf8'))
export const sha256 = value => createHash('sha256').update(value).digest('hex')
const {version, references, registryProjectionSHA256} = read('.github/solovey-sources.json')
assert.equal(version, 1, 'unsupported source registry projection')
assert.deepEqual(Object.keys(references), ['host.module', 'product.module'], 'unexpected source registry fields')
assert.equal(sha256(JSON.stringify({version, references})), registryProjectionSHA256, 'source registry projection digest drift')

const githubModule = /^github\.com\/[A-Za-z0-9-]+\/solovey-(?:host|ui)$/
export const hostModule = references['host.module']
export const productModule = references['product.module']
export const {originalModule} = read('provenance/module-path-transition.json')
for (const [module, slug] of [[hostModule, 'host'], [productModule, 'ui'], [originalModule, 'host']]) {
  assert.match(module, githubModule, 'invalid source module')
  assert.ok(module.endsWith(`/solovey-${slug}`), `expected the solovey-${slug} module`)
}

const escaped = hostModule.replaceAll('.', '\\.')
const selfImport = new RegExp(`^([\\t ]*(?:import[\\t ]+)?(?:(?:[A-Za-z_][A-Za-z0-9_]*|\\.)[\\t ]+)?")${escaped}(/[A-Za-z0-9_/-]+"[\\t ]*)$`, 'gm')
export const originalImportBytes = source => source.replace(selfImport, `$1${originalModule}$2`)
