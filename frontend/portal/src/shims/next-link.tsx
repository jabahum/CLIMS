import type { AnchorHTMLAttributes, Ref } from 'react';
import { Link as RouterLink } from 'react-router-dom';

/*
 * `next/link` for the portal build. An app path becomes a router link under the
 * portal's basename; an absolute URL stays a plain anchor.
 */
interface LinkProps extends Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href'> {
  href: string;
  replace?: boolean;
  scroll?: boolean;
  prefetch?: boolean | null;
  ref?: Ref<HTMLAnchorElement>;
}

export default function Link({
  href,
  replace,
  scroll,
  prefetch: _prefetch,
  children,
  ...rest
}: LinkProps) {
  if (/^[a-z][a-z\d+.-]*:/i.test(href) || href.startsWith('//')) {
    return (
      <a href={href} {...rest}>
        {children}
      </a>
    );
  }
  return (
    <RouterLink to={href} replace={replace} preventScrollReset={scroll === false} {...rest}>
      {children}
    </RouterLink>
  );
}
