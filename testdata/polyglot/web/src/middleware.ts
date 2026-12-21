export function middleware(request: Request) {
  return request;
}
export const config = { matcher: ["/settings/:path*"] };
