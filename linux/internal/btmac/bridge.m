#import <Foundation/Foundation.h>
#import <IOBluetooth/IOBluetooth.h>
#include <string.h>
#include <sys/socket.h>
#include <unistd.h>
#include <pthread.h>

extern void goLcbtConn(int fd);

@interface LCConn : NSObject <IOBluetoothRFCOMMChannelDelegate>
@property (nonatomic, strong) IOBluetoothRFCOMMChannel *channel;
@property (nonatomic) int fd;
@end

static void *lc_reader(void *arg) {
    LCConn *c = (__bridge_transfer LCConn *)arg;
    uint8_t buf[1024];
    while (1) {
        ssize_t n = read(c.fd, buf, sizeof(buf));
        if (n <= 0) break;
        size_t off = 0;
        while (off < (size_t)n) {
            UInt16 chunk = (n - off) > 1000 ? 1000 : (UInt16)(n - off);
            IOReturn r = [c.channel writeSync:(void *)(buf + off) length:chunk];
            if (r != kIOReturnSuccess) { [c.channel closeChannel]; return NULL; }
            off += chunk;
        }
    }
    [c.channel closeChannel];
    return NULL;
}

@implementation LCConn
- (void)rfcommChannelData:(IOBluetoothRFCOMMChannel *)channel data:(void *)dataPointer length:(size_t)dataLength {
    const uint8_t *p = dataPointer;
    size_t left = dataLength;
    while (left > 0) {
        ssize_t n = write(self.fd, p, left);
        if (n <= 0) break;
        p += n;
        left -= (size_t)n;
    }
}
- (void)rfcommChannelClosed:(IOBluetoothRFCOMMChannel *)channel {
    if (self.fd >= 0) { close(self.fd); self.fd = -1; }
}
- (void)rfcommChannelOpenComplete:(IOBluetoothRFCOMMChannel *)channel status:(IOReturn)error {}
@end

@interface LCBluetooth : NSObject
@property (nonatomic, strong) NSMutableSet *conns;
@end

@implementation LCBluetooth
- (instancetype)init {
    self = [super init];
    if (self) { _conns = [NSMutableSet set]; }
    return self;
}
- (void)newChannel:(IOBluetoothUserNotification *)notification channel:(IOBluetoothRFCOMMChannel *)channel {
    int fds[2];
    if (socketpair(AF_UNIX, SOCK_STREAM, 0, fds) != 0) return;
    LCConn *c = [LCConn new];
    c.channel = channel;
    c.fd = fds[1];
    [channel setDelegate:c];
    [self.conns addObject:c];
    goLcbtConn(fds[0]);
    pthread_t th;
    void *arg = (__bridge_retained void *)c;
    if (pthread_create(&th, NULL, lc_reader, arg) == 0) {
        pthread_detach(th);
    } else {
        CFRelease(arg);
        close(fds[1]);
    }
}
@end

static LCBluetooth *gServer = nil;
static IOBluetoothUserNotification *gNotification = nil;

char *lcbt_address(void) {
    @autoreleasepool {
        IOBluetoothHostController *hc = [IOBluetoothHostController defaultController];
        NSString *addr = hc ? [hc addressAsString] : nil;
        if (!addr) return NULL;
        return strdup([addr UTF8String]);
    }
}

int lcbt_start(const char *name, int *channelOut) {
    @autoreleasepool {
        NSString *serviceName = name ? [NSString stringWithUTF8String:name] : @"Localcomm";
        BluetoothRFCOMMChannelID channel = 3;
        NSData *uuid16Data(uint16_t v) {
            uint8_t b[2] = {(uint8_t)(v >> 8), (uint8_t)v};
            return [NSData dataWithBytes:b length:2];
        }
        NSData *uintData(const void *bytes, NSUInteger len) {
            return [NSData dataWithBytes:bytes length:len];
        }
        uint16_t base = 0x0100, lang = 0x656E, enc = 0x006A, ver = 0x0102;
        uint8_t chByte = (uint8_t)channel;
        NSDictionary *dict = @{
            @"0001": @[ uuid16Data(0x1101) ],
            @"0004": @[ @[ uuid16Data(0x0100) ],
                        @[ uuid16Data(0x0003), uintData(&chByte, 1) ] ],
            @"0005": @[ uuid16Data(0x1002) ],
            @"0006": @[ uintData(&lang, 2), uintData(&enc, 2), uintData(&base, 2) ],
            @"0009": @[ @[ uuid16Data(0x1101), uintData(&ver, 2) ] ],
            @"0100": serviceName,
        };
        IOBluetoothSDPServiceRecord *record = [IOBluetoothSDPServiceRecord publishedServiceRecordWithDictionary:dict];
        if (!record) return -1;
        BluetoothRFCOMMChannelID id = 0;
        if ([record getRFCOMMChannelID:&id] != kIOReturnSuccess) return -2;
        if (channelOut) *channelOut = id;
        gServer = [LCBluetooth new];
        gNotification = [IOBluetoothRFCOMMChannel registerForChannelOpenNotifications:gServer
            selector:@selector(newChannel:channel:)
            withChannelID:id
            direction:(IOBluetoothUserNotificationChannelDirection)1];
        if (!gNotification) return -3;
        return 0;
    }
}

void lcbt_stop(void) {
    if (gNotification) {
        [gNotification unregister];
        gNotification = nil;
    }
    gServer = nil;
}
