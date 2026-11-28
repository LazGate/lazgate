#import <Foundation/Foundation.h>
#include <dlfcn.h>
int main(int argc,char **argv){ @autoreleasepool {
 void *h=dlopen(argv[1],RTLD_NOW|RTLD_LOCAL); if(!h){fprintf(stderr,"%s\n",dlerror());return 2;}
 NSString *(*version)(void)=dlsym(h,"LibboxVersion"); if(version) printf("%s\n",[version() UTF8String]);
 if(argc>2){BOOL (*check)(NSString *,NSError **)=dlsym(h,"LibboxCheckConfig"); NSError *err=nil;NSString *s=[NSString stringWithContentsOfFile:@(argv[2]) encoding:NSUTF8StringEncoding error:&err]; if(!check||!s)return 3;BOOL ok=check(s,&err);printf("check=%d %s\n",ok,err?[[err description] UTF8String]:"");return ok?0:1;}
 }return 0;}
