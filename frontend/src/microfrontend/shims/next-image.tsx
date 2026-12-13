import type { ImgHTMLAttributes } from 'react';

/*
 * `next/image` for the portal build: a plain <img>. Under Vite a static import
 * is a URL string (inlined in a library build); under Next.js it is an object.
 */
interface StaticImage {
  src: string;
}

interface ImageProps extends Omit<ImgHTMLAttributes<HTMLImageElement>, 'src'> {
  src: string | StaticImage;
  priority?: boolean;
  quality?: number;
  placeholder?: string;
  unoptimized?: boolean;
}

export default function Image({
  src,
  alt,
  priority: _priority,
  quality: _quality,
  placeholder: _placeholder,
  unoptimized: _unoptimized,
  ...rest
}: ImageProps) {
  // This is the stand-in for next/image, so it renders the plain element.
  // eslint-disable-next-line @next/next/no-img-element
  return <img src={typeof src === 'string' ? src : src.src} alt={alt} {...rest} />;
}
