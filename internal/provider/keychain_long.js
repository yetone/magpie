ObjC.import('Foundation');
ObjC.import('Security');
ObjC.bindFunction('SecKeychainOpen', ['int', ['void *', 'void *']]);
ObjC.bindFunction('SecKeychainFindGenericPassword', ['int', ['void *', 'unsigned int', 'void *', 'unsigned int', 'void *', 'void *', 'void *', 'void *']]);
ObjC.bindFunction('SecKeychainItemModifyAttributesAndData', ['int', ['void *', 'void *', 'unsigned int', 'void *']]);
function run() {
  const input = INPUT;
  const data = name => $.NSData.alloc.initWithBase64EncodedStringOptions($(input[name]), 0);
  const service = data('service'), account = data('account'), secret = data('secret');
  const keychain = Ref('void *'), item = Ref('void *');
  let status = 0;
  if (input.keychain) {
    status = $.SecKeychainOpen(data('keychain').bytes, keychain);
    if (status) return status;
  }
  status = $.SecKeychainFindGenericPassword(input.keychain ? keychain[0] : null, service.length, service.bytes,
    account.length, account.length ? account.bytes : null, null, null, item);
  if (status) return status;
  return $.SecKeychainItemModifyAttributesAndData(item[0], null, secret.length, secret.bytes);
}
